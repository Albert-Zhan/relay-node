package messaging

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"gorm.io/gorm"
)

func loginRejected(err error) bool {
	return errors.Is(err, store.ErrTelegramLogin) || errors.Is(err, store.ErrPortalPassword) || errors.Is(err, gorm.ErrRecordNotFound)
}
func (m *Manager) loginCode(tx *gorm.DB, update, tgID int64, code string, now time.Time) error {
	code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	rows := []store.TelegramLoginChallenge{}
	if len(code) == 8 {
		if err := tx.Where("telegram_id=? AND verification_code=? AND status='confirming' AND expires_at>?", tgID, code, now).Limit(2).Find(&rows).Error; err != nil {
			return err
		}
	}
	text := "核对码无效或请求已过期，请在网站重新发起。"
	if len(rows) == 1 {
		err := m.Store.ApproveTelegramLoginTx(tx, rows[0].ID, tgID, true, now)
		if err != nil && !loginRejected(err) {
			return err
		}
		if err == nil {
			text = "已确认，请回到发起请求的浏览器完成登录。"
		}
	}
	return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{Channel: "telegram", TelegramID: tgID, Action: "private", DedupeKey: fmt.Sprintf("update:%d:login-code", update), Priority: 1}, Payload{Text: text})
}
func (m *Manager) loginRequest(tx *gorm.DB, update, tgID int64, id string, now time.Time) error {
	ch, err := m.Store.PrepareTelegramLoginTx(tx, id, tgID, now)
	if err != nil {
		if !loginRejected(err) {
			return err
		}
		return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{Channel: "telegram", TelegramID: tgID, Action: "private", DedupeKey: fmt.Sprintf("update:%d:login-rejected", update), Priority: 5}, Payload{Text: "登录请求不可用。请先在用户中心绑定并开启 Telegram 登录，再从网站登录页重新发起。"})
	}
	return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{UserID: ch.UserID, Channel: "telegram", TelegramID: tgID, Action: "telegram_login_prompt", DedupeKey: fmt.Sprintf("update:%d:login", update), Priority: 1, ExpiresAt: ch.ExpiresAt}, Payload{LoginID: ch.ID})
}
func (m *Manager) loginCallback(tx *gorm.DB, update int64, cb telegram.Callback, now time.Time) error {
	if cb.From.ID <= 0 || cb.From.IsBot || cb.Message == nil || cb.Message.Chat.Type != "private" || cb.Message.Chat.ID != cb.From.ID || cb.Message.From == nil || cb.Message.From.ID != m.BotID() {
		return nil
	}
	parts := strings.Split(cb.Data, ":")
	if len(parts) != 3 || parts[0] != "tglogin" || !store.ValidTelegramLoginID(parts[1]) || (parts[2] != "yes" && parts[2] != "no") {
		return nil
	}
	n, err := commandRate.Run(tx.Statement.Context, m.Redis, []string{fmt.Sprintf("%s:tg:login-callback:%d", m.Config.RedisPrefix, cb.From.ID)}).Int()
	if err != nil {
		return err
	}
	if n > 10 {
		return nil
	}
	err = m.Store.ApproveTelegramLoginTx(tx, parts[1], cb.From.ID, parts[2] == "yes", now)
	text := "请求已拒绝。"
	if parts[2] == "yes" {
		text = "已确认，请回到发起请求的浏览器完成登录。"
	}
	if err != nil {
		if !loginRejected(err) {
			return err
		}
		text = "请求已过期、已处理或不属于当前账户，请在网站重新发起。"
	}
	return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{Channel: "telegram", TelegramID: cb.From.ID, Action: "telegram_login_ack", DedupeKey: fmt.Sprintf("update:%d:login-ack", update), Priority: 0, ExpiresAt: now.Add(30 * time.Second)}, Payload{CallbackID: cb.ID, Text: text})
}
func (m *Manager) deliverTelegramLogin(ctx context.Context, row store.NotificationDelivery, now time.Time) error {
	var p Payload
	if err := m.Store.DeliveryPayload(row, &p); err != nil {
		return err
	}
	if row.Action == "telegram_login_ack" {
		return m.Bot.Call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": p.CallbackID, "text": p.Text, "cache_time": 0}, nil)
	}
	var ch store.TelegramLoginChallenge
	db := m.Store.DB.WithContext(ctx)
	if err := db.First(&ch, "id=? AND user_id=? AND telegram_id=? AND status='confirming' AND expires_at>?", p.LoginID, row.UserID, row.TelegramID, now).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errCancel
		}
		return err
	}
	var count int64
	if err := db.Table("telegram_bindings b").Joins("JOIN portal_accounts a ON a.user_id=b.user_id").Joins("JOIN users u ON u.id=b.user_id").Where("b.user_id=? AND b.telegram_id=? AND b.login_enabled=TRUE AND b.login_version=? AND a.disabled=FALSE AND a.session_version=? AND a.mfa_version=? AND u.deleted_at IS NULL", ch.UserID, ch.TelegramID, ch.BindingVersion, ch.SessionVersion, ch.MFAVersion).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return errCancel
	}
	code := ch.VerificationCode[:4] + "-" + ch.VerificationCode[4:]
	text := fmt.Sprintf("网站登录确认\n站点：%s\n浏览器：%s\n来源 IP：%s\n核对码：%s\n\n请先核对网站显示的核对码。确认后将允许发起请求的浏览器登录你的账户；若不是你发起的请求，请拒绝。网站双重认证仍需在浏览器完成。\n\n按钮不可用时，可回复：/login %s", m.Config.PublicURL, ch.BrowserLabel, ch.IP, code, code)
	buttons := map[string]any{"inline_keyboard": [][]map[string]string{{{"text": "确认登录", "callback_data": "tglogin:" + ch.ID + ":yes"}, {"text": "拒绝", "callback_data": "tglogin:" + ch.ID + ":no"}}}}
	return m.send(ctx, row.TelegramID, text, buttons)
}
