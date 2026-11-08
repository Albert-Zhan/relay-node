// Package messaging delivers durable notifications and handles authenticated bot updates.
package messaging

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/mailer"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type Manager struct {
	Store  *store.Store
	Redis  *redis.Client
	Config config.Config
	Mail   mailer.Sender
	Bot    telegram.API
}
type Payload struct {
	LoginID    string `json:"login_id"`
	CallbackID string `json:"callback_id"`
	EventID    uint64 `json:"event_id"`
	Email      string `json:"email"`
	Version    int64  `json:"version"`
	Text       string `json:"text"`
	Command    string `json:"command"`
	ActorID    int64  `json:"actor_id"`
	TargetID   int64  `json:"target_id"`
	MessageID  int64  `json:"message_id"`
	IsBot      bool   `json:"is_bot"`
	Admission  bool   `json:"admission"`
	Observed   bool   `json:"observed"`
	Until      int64  `json:"until"`
}

var errCancel = errors.New("delivery no longer applicable")

func (m *Manager) Enabled() bool { return m != nil && m.Bot != nil }
func (m *Manager) BotID() int64 {
	for i, c := range m.Config.Telegram.Token {
		if c == ':' {
			v, _ := strconv.ParseInt(m.Config.Telegram.Token[:i], 10, 64)
			return v
		}
	}
	return 0
}
func (m *Manager) Run(ctx context.Context) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	nextScan := time.Time{}
	nextCleanup := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			work, cancel := context.WithTimeout(ctx, 20*time.Second)
			if !now.Before(nextScan) {
				if err := m.Scan(work, now.UTC()); err != nil {
					log.Print("notification scan failed")
				}
				nextScan = now.Add(30 * time.Second)
			}
			if !now.Before(nextCleanup) {
				if err := m.Cleanup(work, now.UTC()); err != nil {
					log.Print("notification cleanup failed")
				}
				nextCleanup = now.Add(time.Hour)
			}
			if err := m.ExpandOperations(work, now.UTC()); err != nil {
				log.Print("operations expansion failed")
			}
			if err := m.Store.ExpandBroadcasts(work, now.UTC()); err != nil {
				log.Print("notification broadcast expansion failed")
			}
			if err := m.Store.ExpandNotifications(work, now.UTC()); err != nil {
				log.Print("notification expansion failed")
			}
			if _, err := m.DeliverOne(work, now.UTC()); err != nil {
				log.Print("notification delivery state failed")
			}
			cancel()
		}
	}
}
func (m *Manager) Scan(ctx context.Context, now time.Time) error {
	if err := m.Store.ScanUserUsageReports(ctx, now); err != nil {
		return err
	}
	if err := m.ScanOperations(ctx, now); err != nil {
		return err
	}
	if err := m.Store.ScanNotificationAlerts(ctx, now); err != nil {
		return err
	}
	if err := m.Store.ScanMaintenanceNotifications(ctx, now); err != nil {
		return err
	}
	if m.Bot == nil {
		return nil
	}
	return m.Store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var members []store.TelegramMember
		if err := tx.Where("status IN ('member','restricted') AND next_check_at <= ?", now).Order("next_check_at").Limit(100).Find(&members).Error; err != nil {
			return err
		}
		for _, member := range members {
			var g store.TelegramGroup
			if err := tx.First(&g, member.GroupID).Error; err != nil {
				return err
			}
			if g.Enabled && (g.KickOnExpired || g.KickOnUnbind) {
				if err := m.queueGroup(tx, g, "policy", Payload{TargetID: member.TelegramID, Observed: true}, fmt.Sprintf("member:%d:%d:%d", g.ID, member.TelegramID, member.NextCheckAt.Unix()), now); err != nil {
					return err
				}
			}
			if err := tx.Model(&member).Update("next_check_at", now.Add(5*time.Minute)).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func (m *Manager) Cleanup(ctx context.Context, now time.Time) error {
	db := m.Store.DB.WithContext(ctx)
	// Bound each delete; repeated hourly passes avoid locking a large history table.
	for _, q := range []struct {
		model     any
		condition string
		cutoff    time.Time
	}{
		{&store.OperationEvent{}, "created_at < ? AND expanded_at IS NOT NULL", now.AddDate(0, 0, -90)},
		{&store.TelegramUpdate{}, "created_at < ?", now.AddDate(0, 0, -7)},
		{&store.TelegramBindToken{}, "expires_at < ?", now},
		{&store.NotificationDelivery{}, "status IN ('sent','failed','cancelled') AND created_at < ?", now.AddDate(0, 0, -30)},
		{&store.TelegramModerationLog{}, "created_at < ?", now.AddDate(0, 0, -90)},
		{&store.Notification{}, "created_at < ? AND NOT EXISTS(SELECT 1 FROM notification_deliveries d WHERE d.notification_id=notifications.id AND d.status IN ('pending','sending'))", now.AddDate(0, 0, -90)},
	} {
		if err := db.Where(q.condition, q.cutoff).Limit(1000).Delete(q.model).Error; err != nil {
			return err
		}
	}
	return nil
}

var deliveryRate = redis.NewScript(`if redis.call('EXISTS',KEYS[1])==1 or redis.call('EXISTS',KEYS[2])==1 then return 0 end;redis.call('PSETEX',KEYS[1],200,'1');redis.call('PSETEX',KEYS[2],ARGV[1],'1');return 1`)

func (m *Manager) DeliverOne(ctx context.Context, now time.Time) (bool, error) {
	row, err := m.Store.ClaimDelivery(ctx, now)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	finish := func(status, code string, retry *time.Time) (bool, error) {
		return true, m.Store.CompleteDelivery(ctx, row, status, code, retry)
	}
	if !row.ExpiresAt.After(now) {
		return finish("cancelled", "expired", nil)
	}
	if row.Channel == "telegram" {
		if m.Bot == nil {
			return finish("cancelled", "telegram_disabled", nil)
		}
		chat := row.TelegramID
		period := 1000
		if row.GroupID > 0 {
			var g store.TelegramGroup
			if err = m.Store.DB.WithContext(ctx).First(&g, row.GroupID).Error; err != nil {
				return finish("cancelled", "group_missing", nil)
			}
			chat = g.ChatID
			// Group message limits do not apply to member checks or moderation RPCs.
			// Otherwise a large group could wait hours for its periodic eligibility pass.
			period = 200
			if row.Action == "announcement" || row.Action == "public_help" || row.Action == "operations" || (g.WelcomeEnabled && (row.Action == "policy" || row.Action == "join_request")) {
				period = 3100
				if row.Action == "policy" {
					var p Payload
					if m.Store.DeliveryPayload(row, &p) == nil && p.Observed {
						period = 200
					}
				}
			}
		}
		ok, e := deliveryRate.Run(ctx, m.Redis, []string{m.Config.RedisPrefix + ":tg:rate:global", fmt.Sprintf("%s:tg:rate:chat:%d", m.Config.RedisPrefix, chat)}, period).Int()
		if e != nil {
			err = errors.New("rate service unavailable")
		} else if ok == 0 {
			at := now.Add(time.Second)
			return finish("pending", "rate_limited", &at)
		}
	}
	if err == nil {
		switch row.Action {
		case "telegram_login_prompt", "telegram_login_ack":
			err = m.deliverTelegramLogin(ctx, row, now)
		case "operations":
			err = m.deliverOperation(ctx, row, now)
		case "notification":
			err = m.deliverNotification(ctx, row, now)
		case "leave":
			var n int64
			err = m.Store.DB.WithContext(ctx).Model(&store.TelegramGroup{}).Where("chat_id=? AND enabled=TRUE", row.TelegramID).Count(&n).Error
			if err == nil && n > 0 {
				err = errCancel
			}
			if err == nil {
				err = m.Bot.Call(ctx, "leaveChat", map[string]any{"chat_id": row.TelegramID}, nil)
			}
		default:
			var p Payload
			if err = m.Store.DeliveryPayload(row, &p); err == nil {
				if row.GroupID > 0 {
					err = m.deliverGroup(ctx, row, p, now)
				} else {
					err = m.deliverPrivate(ctx, row, p, now)
				}
			}
		}
	}

	if errors.Is(err, errCancel) || errors.Is(err, gorm.ErrRecordNotFound) {
		return finish("cancelled", "no_longer_applicable", nil)
	}
	if err == nil {
		return finish("sent", "", nil)
	}
	reason := "delivery_unavailable"
	var apiErr *telegram.APIError
	if errors.As(err, &apiErr) {
		reason = telegram.ErrorCode(err)
		if apiErr.Code == 400 || apiErr.Code == 401 || apiErr.Code == 403 {
			return finish("failed", reason, nil)
		}
	}
	if row.Attempts >= 8 {
		return finish("failed", reason, nil)
	}
	delay := time.Duration(1<<min(row.Attempts, 10)) * time.Second
	if apiErr != nil && apiErr.RetryAfter > 0 {
		delay = time.Duration(min(apiErr.RetryAfter, 86400)) * time.Second
	}
	retry := now.Add(delay)
	return finish("pending", reason, &retry)
}
func (m *Manager) deliverNotification(ctx context.Context, row store.NotificationDelivery, now time.Time) error {
	db := m.Store.DB.WithContext(ctx)
	var u store.User
	var a store.PortalAccount
	var n store.Notification
	if err := db.First(&u, "id=? AND deleted_at IS NULL", row.UserID).Error; err != nil {
		return err
	}
	if err := db.First(&a, "user_id=? AND disabled=FALSE", row.UserID).Error; err != nil {
		return err
	}
	if err := db.First(&n, "id=? AND user_id=?", row.NotificationID, row.UserID).Error; err != nil {
		return err
	}
	p, err := m.Store.NotificationPrefs(ctx, row.UserID)
	if err != nil {
		return err
	}
	if !store.NotificationCurrent(n, u, p, now) {
		return errCancel
	}
	body := n.Title + "\n\n" + n.Body + "\n\n" + m.Config.PublicURL + "/user#/notifications"
	if row.Channel == "email" {
		if m.Mail == nil || !p.EmailEnabled || a.EmailVerifiedAt == nil {
			return errCancel
		}
		return m.Mail.Send(ctx, a.Email, n.Title, body)
	}
	if !p.TelegramEnabled {
		return errCancel
	}
	var b store.TelegramBinding
	if err = db.First(&b, "user_id=? AND telegram_id=?", row.UserID, row.TelegramID).Error; err != nil {
		return err
	}
	return m.send(ctx, b.TelegramID, body, nil)
}
func (m *Manager) send(ctx context.Context, chat int64, text string, keyboard any) error {
	// Telegram counts UTF-16 units for message bounds. Leave space for all scripts.
	units := 0
	for i, r := range text {
		n := 1
		if r > 0xffff {
			n = 2
		}
		if units+n > 4000 {
			text = text[:i]
			break
		}
		units += n
	}
	input := map[string]any{"chat_id": chat, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}
	if keyboard != nil {
		input["reply_markup"] = keyboard
	}
	return m.Bot.Call(ctx, "sendMessage", input, nil)
}
