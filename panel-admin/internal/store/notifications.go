package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type NotificationPreferences struct {
	DailyUsage        bool      `json:"daily_usage"`
	UserID            uint64    `gorm:"primaryKey" json:"-"`
	EmailEnabled      bool      `json:"email_enabled"`
	TelegramEnabled   bool      `json:"telegram_enabled"`
	LowTraffic        bool      `json:"low_traffic"`
	Expiry            bool      `json:"expiry"`
	Payments          bool      `json:"payments"`
	Plans             bool      `json:"plans"`
	Tickets           bool      `json:"tickets"`
	Maintenance       bool      `json:"maintenance"`
	Announcements     bool      `json:"announcements"`
	BotSubscription   bool      `json:"bot_subscription"`
	LowTrafficPercent int       `json:"low_traffic_percent"`
	ExpiryDays        int       `json:"expiry_days"`
	UpdatedAt         time.Time `json:"-"`
}

func DefaultNotificationPreferences(id uint64) NotificationPreferences {
	return NotificationPreferences{UserID: id, LowTraffic: true, Expiry: true, Payments: true, Plans: true, Tickets: true, Maintenance: true, Announcements: true, LowTrafficPercent: 10, ExpiryDays: 3}
}
func (p NotificationPreferences) Enabled(kind string) bool {
	switch kind {
	case "daily_usage":
		return p.DailyUsage
	case "low_traffic":
		return p.LowTraffic
	case "expiry":
		return p.Expiry
	case "payment":
		return p.Payments
	case "plan":
		return p.Plans
	case "ticket":
		return p.Tickets
	case "maintenance":
		return p.Maintenance
	case "announcement":
		return p.Announcements
	default:
		return true
	}
}
func NotificationPrefsTx(tx *gorm.DB, id uint64) (NotificationPreferences, error) {
	p := DefaultNotificationPreferences(id)
	err := tx.First(&p, "user_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return DefaultNotificationPreferences(id), nil
	}
	return p, err
}
func (s *Store) NotificationPrefs(ctx context.Context, id uint64) (NotificationPreferences, error) {
	return NotificationPrefsTx(s.DB.WithContext(ctx), id)
}
func (s *Store) SaveNotificationPrefs(ctx context.Context, id uint64, version int64, p NotificationPreferences, ip string) error {
	if p.LowTrafficPercent < 1 || p.LowTrafficPercent > 50 || p.ExpiryDays < 1 || p.ExpiryDays > 30 {
		return commerceError("流量阈值须为 1–50%，到期提醒须为提前 1–30 天")
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, id, version); err != nil {
			return err
		}
		if p.TelegramEnabled {
			var n int64
			if err := tx.Model(&TelegramBinding{}).Where("user_id=?", id).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return commerceError("请先绑定 Telegram")
			}
		}
		p.UserID, p.UpdatedAt = id, time.Now().UTC()
		if err := tx.Save(&p).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, id, "notification.preferences", ip)
	})
}

type Notification struct {
	ID         uint64     `json:"id"`
	UserID     uint64     `json:"-"`
	Kind       string     `json:"kind"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	DedupeKey  string     `json:"-"`
	ExpandedAt *time.Time `json:"-"`
	ReadAt     *time.Time `json:"read_at"`
	CreatedAt  time.Time  `json:"created_at"`
}
type NotificationDelivery struct {
	ID             uint64     `json:"id"`
	NotificationID uint64     `json:"notification_id"`
	UserID         uint64     `json:"user_id"`
	GroupID        uint64     `json:"group_id"`
	TelegramID     int64      `json:"telegram_id"`
	Channel        string     `json:"channel"`
	Action         string     `json:"action"`
	PayloadCipher  []byte     `json:"-"`
	DedupeKey      string     `json:"-"`
	Priority       int        `json:"priority"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextAttemptAt  time.Time  `json:"next_attempt_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	LeaseToken     string     `json:"-"`
	LeaseUntil     *time.Time `json:"-"`
	LastError      string     `json:"last_error"`
	SentAt         *time.Time `json:"sent_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func NotificationTx(tx *gorm.DB, userID uint64, kind, title, body, key string) error {
	prefs, err := NotificationPrefsTx(tx, userID)
	if err != nil {
		return err
	}
	if !prefs.Enabled(kind) {
		return nil
	}
	row := Notification{UserID: userID, Kind: kind, Title: clipText(title, 150), Body: clipText(body, 3000), DedupeKey: key, CreatedAt: time.Now().UTC()}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}
func (s *Store) QueueDeliveryTx(tx *gorm.DB, row NotificationDelivery, payload any) error {
	now := time.Now().UTC()
	if row.Status == "" {
		row.Status = "pending"
	}
	row.CreatedAt, row.UpdatedAt = now, now
	if row.NextAttemptAt.IsZero() {
		row.NextAttemptAt = now
	}
	if row.ExpiresAt.IsZero() {
		row.ExpiresAt = now.Add(15 * time.Minute)
	}
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		row.PayloadCipher = s.Box.Seal(raw, "notification.delivery.v1")
	}
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}
func (s *Store) DeliveryPayload(row NotificationDelivery, out any) error {
	raw, err := s.Box.Open(row.PayloadCipher, "notification.delivery.v1")
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
func (s *Store) ExpandNotifications(ctx context.Context, now time.Time) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []Notification
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("expanded_at IS NULL").Order("id ASC").Limit(100).Find(&rows).Error; err != nil {
			return err
		}
		for _, n := range rows {
			p, err := NotificationPrefsTx(tx, n.UserID)
			if err != nil {
				return err
			}
			var account PortalAccount
			err = tx.First(&account, "user_id = ? AND disabled = ?", n.UserID, false).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && p.Enabled(n.Kind) {
				if p.EmailEnabled && account.EmailVerifiedAt != nil {
					if err = s.QueueDeliveryTx(tx, NotificationDelivery{NotificationID: n.ID, UserID: n.UserID, Channel: "email", Action: "notification", DedupeKey: fmt.Sprintf("notification:%d:email", n.ID), Priority: 20, ExpiresAt: now.Add(3 * 24 * time.Hour)}, nil); err != nil {
						return err
					}
				}
				if p.TelegramEnabled {
					var binding TelegramBinding
					err = tx.First(&binding, "user_id = ?", n.UserID).Error
					if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
						return err
					}
					if err == nil {
						if err = s.QueueDeliveryTx(tx, NotificationDelivery{NotificationID: n.ID, UserID: n.UserID, TelegramID: binding.TelegramID, Channel: "telegram", Action: "notification", DedupeKey: fmt.Sprintf("notification:%d:telegram", n.ID), Priority: 20, ExpiresAt: now.Add(3 * 24 * time.Hour)}, nil); err != nil {
							return err
						}
					}
				}
			}
			if err := tx.Model(&Notification{}).Where("id = ?", n.ID).Update("expanded_at", now).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *Store) ClaimDelivery(ctx context.Context, now time.Time) (NotificationDelivery, error) {
	var row NotificationDelivery
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("(status = 'pending' AND next_attempt_at <= ?) OR (status = 'sending' AND lease_until < ?)", now, now).Order("priority ASC,id ASC").First(&row).Error; err != nil {
			return err
		}
		row.Status, row.LeaseToken = "sending", secret.Token()
		until := now.Add(time.Minute)
		row.LeaseUntil = &until
		row.Attempts++
		row.UpdatedAt = now
		return tx.Save(&row).Error
	})
	return row, err
}
func (s *Store) CompleteDelivery(ctx context.Context, row NotificationDelivery, status, reason string, retryAt *time.Time) error {
	values := map[string]any{"status": status, "last_error": reason, "lease_token": "", "lease_until": nil, "updated_at": time.Now().UTC()}
	if status == "sent" {
		values["sent_at"] = time.Now().UTC()
	}
	if retryAt != nil {
		values["next_attempt_at"] = *retryAt
	}
	if status == "pending" && reason == "rate_limited" {
		values["attempts"] = gorm.Expr("GREATEST(attempts - 1,0)")
	}
	return s.DB.WithContext(ctx).Model(&NotificationDelivery{}).Where("id = ? AND status = ? AND lease_token = ?", row.ID, "sending", row.LeaseToken).Updates(values).Error
}
func LowTrafficKey(u User) string { return fmt.Sprintf("low:%d:%d", u.ID, u.NotificationTrafficEpoch) }
func ExpiryKey(u User, days int) string {
	if u.ExpiresAt == nil {
		return ""
	}
	return fmt.Sprintf("expiry:%d:%s:%d", u.ID, u.ExpiresAt.UTC().Format("20060102150405"), days)
}
func LowTrafficDue(u User, p NotificationPreferences) bool {
	if u.Quota <= 0 {
		return false
	}
	remaining := u.Quota - u.Upload - u.Download
	threshold := u.Quota/100*int64(p.LowTrafficPercent) + u.Quota%100*int64(p.LowTrafficPercent)/100
	return remaining <= threshold
}
func NotificationCurrent(n Notification, u User, p NotificationPreferences, now time.Time) bool {
	if !p.Enabled(n.Kind) {
		return false
	}
	if n.Kind == "low_traffic" {
		return n.DedupeKey == LowTrafficKey(u) && LowTrafficDue(u, p)
	}
	if n.Kind == "expiry" {
		if u.ExpiresAt == nil {
			return false
		}
		if strings.HasSuffix(n.DedupeKey, ":0") {
			return n.DedupeKey == ExpiryKey(u, 0) && !u.ExpiresAt.After(now)
		}
		return n.DedupeKey == ExpiryKey(u, p.ExpiryDays) && u.ExpiresAt.After(now) && !u.ExpiresAt.After(now.AddDate(0, 0, p.ExpiryDays))
	}
	return true
}
func (s *Store) ScanNotificationAlerts(ctx context.Context, now time.Time) error {
	var ids []uint64
	err := s.DB.WithContext(ctx).Raw(`SELECT u.id FROM users u JOIN portal_accounts a ON a.user_id=u.id
 LEFT JOIN notification_preferences p ON p.user_id=u.id
 WHERE u.deleted_at IS NULL AND u.enabled=TRUE AND a.disabled=FALSE AND (
 (COALESCE(p.low_traffic,TRUE)=TRUE AND u.quota>0 AND CAST(u.upload AS DECIMAL(30,0))+u.download >= CAST(u.quota AS DECIMAL(30,0))*(100-COALESCE(p.low_traffic_percent,10))/100
 AND NOT EXISTS(SELECT 1 FROM notifications n WHERE n.dedupe_key=CONCAT('low:',u.id,':',u.notification_traffic_epoch)))
 OR (COALESCE(p.expiry,TRUE)=TRUE AND u.expires_at IS NOT NULL AND u.expires_at<=DATE_ADD(?,INTERVAL COALESCE(p.expiry_days,3) DAY)
 AND NOT EXISTS(SELECT 1 FROM notifications n WHERE n.dedupe_key=CONCAT('expiry:',u.id,':',DATE_FORMAT(u.expires_at,'%Y%m%d%H%i%s'),':',IF(u.expires_at<=?,0,COALESCE(p.expiry_days,3))))))
 ORDER BY u.id LIMIT 100`, now, now).Scan(&ids).Error
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err = s.commerceTx(ctx, func(tx *gorm.DB) error {
			u, err := commerceUser(tx, id, 0)
			if err != nil {
				return err
			}
			p, err := NotificationPrefsTx(tx, id)
			if err != nil {
				return err
			}
			if p.LowTraffic && LowTrafficDue(u, p) {
				remaining := max(int64(0), u.Quota-u.Upload-u.Download)
				if err = NotificationTx(tx, id, "low_traffic", "流量不足提醒", fmt.Sprintf("当前剩余流量 %.2f GiB，已达到你设置的 %d%% 提醒阈值。", float64(remaining)/(1<<30), p.LowTrafficPercent), LowTrafficKey(u)); err != nil {
					return err
				}
			}
			if p.Expiry && u.ExpiresAt != nil && !u.ExpiresAt.After(now.AddDate(0, 0, p.ExpiryDays)) {
				days := p.ExpiryDays
				title := "服务即将到期"
				if !u.ExpiresAt.After(now) {
					days = 0
					title = "服务已到期"
				}
				return NotificationTx(tx, id, "expiry", title, "服务到期时间："+u.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")+"。请在用户中心查看套餐和续费状态。", ExpiryKey(u, days))
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func clipText(value string, n int) string {
	r := []rune(value)
	if len(r) > n {
		return string(r[:n])
	}
	return value
}
