package httpapi

import (
	"crypto/subtle"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (s *Server) registerNotificationsAPI(admin, user *gin.RouterGroup) {
	user.GET("/notifications", s.userNotifications)
	user.POST("/notifications/read", s.readNotifications)
	user.GET("/notification-preferences", s.notificationPreferences)
	user.PUT("/notification-preferences", s.saveNotificationPreferences)
	user.GET("/telegram", s.telegramBinding)
	user.POST("/telegram/:action", s.changeTelegram)
	admin.GET("/messaging", s.messagingStatus)
	admin.POST("/messaging/telegram/:action", s.telegramSetup)
	admin.GET("/messaging/groups", s.telegramGroups)
	admin.POST("/messaging/groups", s.saveTelegramGroup)
	admin.PUT("/messaging/groups/:id", s.saveTelegramGroup)
	admin.POST("/messaging/groups/:id/check", s.checkTelegramGroup)
	admin.GET("/messaging/moderation", s.telegramModeration)
	admin.GET("/messaging/deliveries", s.notificationDeliveries)
	admin.POST("/messaging/deliveries/:id/retry", s.retryDelivery)
	admin.GET("/messaging/broadcasts", s.notificationBroadcasts)
	admin.POST("/messaging/broadcasts", s.createNotificationBroadcast)
	s.Router.POST("/api/telegram/webhook", s.telegramWebhook)
}
func (s *Server) userNotifications(c *gin.Context) {
	db := s.Store.DB.WithContext(c.Request.Context())
	id := portalUser(c).ID
	page, size := pagination(c)
	var rows []store.Notification
	var total, unread int64
	if err := db.Model(&store.Notification{}).Where("user_id=?", id).Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Model(&store.Notification{}).Where("user_id=? AND read_at IS NULL", id).Count(&unread).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Where("user_id=?", id).Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "unread": unread})
}
func (s *Server) readNotifications(c *gin.Context) {
	var input struct {
		ID uint64 `json:"id"`
	}
	if !bind(c, &input) {
		return
	}
	q := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Notification{}).Where("user_id=? AND read_at IS NULL", portalUser(c).ID)
	if input.ID > 0 {
		q = q.Where("id=?", input.ID)
	}
	if err := q.Update("read_at", time.Now().UTC()).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) notificationPreferences(c *gin.Context) {
	p, err := s.Store.NotificationPrefs(c.Request.Context(), portalUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, p)
}
func (s *Server) saveNotificationPreferences(c *gin.Context) {
	var p store.NotificationPreferences
	if !bind(c, &p) {
		return
	}
	if p.EmailEnabled && s.Mail == nil {
		bad(c, "邮件服务尚未配置")
		return
	}
	if p.TelegramEnabled && !s.Messages.Enabled() {
		bad(c, "Telegram 尚未配置")
		return
	}
	a := portalAccount(c)
	if p.EmailEnabled && a.EmailVerifiedAt == nil {
		bad(c, "请先验证邮箱")
		return
	}
	if p.TelegramEnabled {
		b, err := s.Store.TelegramBinding(c.Request.Context(), a.UserID)
		if err != nil {
			fail(c, err)
			return
		}
		if b == nil {
			bad(c, "请先绑定 Telegram")
			return
		}
	}
	if err := s.Store.SaveNotificationPrefs(c.Request.Context(), a.UserID, a.SessionVersion, p, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) telegramBinding(c *gin.Context) {
	b, err := s.Store.TelegramBinding(c.Request.Context(), portalUser(c).ID)
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"enabled": s.Messages.Enabled(), "username": s.Config.Telegram.Username, "binding": b})
}
func (s *Server) changeTelegram(c *gin.Context) {
	action := c.Param("action")
	if action != "bind" && action != "unbind" {
		bad(c, "不支持的绑定操作")
		return
	}
	if action == "bind" && !s.Messages.Enabled() {
		bad(c, "Telegram 尚未配置")
		return
	}
	a := portalAccount(c)
	if !s.portalLimit(c, fmt.Sprintf("telegram-security:%d", a.UserID), 5, 60) {
		return
	}
	var input struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	token, err := s.Store.ChangeTelegram(c.Request.Context(), a.UserID, a.SessionVersion, sessionHash(c), input.Password, input.Code, action, c.ClientIP(), time.Now().UTC())
	if errors.Is(err, store.ErrPortalPassword) || errors.Is(err, store.ErrFactor) {
		bad(c, "当前密码或双重认证码不正确")
		return
	}
	if err != nil {
		commerceFail(c, err)
		return
	}
	link := ""
	if token != "" {
		link = "https://t.me/" + s.Config.Telegram.Username + "?start=" + token
	}
	writeJSON(c, 200, gin.H{"url": link, "expires_in": 600})
}
func (s *Server) telegramWebhook(c *gin.Context) {
	expected := s.Config.Telegram.WebhookSecret
	provided := c.GetHeader("X-Telegram-Bot-Api-Secret-Token")
	if !s.Messages.Enabled() || expected == "" || subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
		writeJSON(c, 403, gin.H{"error": "invalid webhook"})
		return
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		bad(c, "请求过大或无效")
		return
	}
	var update telegram.Update
	if json.Unmarshal(raw, &update) != nil {
		bad(c, "无效 Telegram 更新")
		return
	}
	if err = s.Messages.HandleUpdate(c.Request.Context(), update, secret.Hash(string(raw)), time.Now().UTC()); err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) messagingStatus(c *gin.Context) {
	result := gin.H{"telegram_enabled": s.Messages.Enabled(), "mail_enabled": s.Mail != nil, "bot_username": s.Config.Telegram.Username, "webhook_url": s.Config.PublicURL + "/api/telegram/webhook"}
	var pending, failed int64
	db := s.Store.DB.WithContext(c.Request.Context())
	for _, q := range []*gorm.DB{db.Model(&store.NotificationDelivery{}).Where("status IN ('pending','sending')").Count(&pending), db.Model(&store.NotificationDelivery{}).Where("status='failed'").Count(&failed)} {
		if q.Error != nil {
			fail(c, q.Error)
			return
		}
	}
	result["pending"], result["failed"] = pending, failed
	writeJSON(c, 200, result)
}
func (s *Server) telegramSetup(c *gin.Context) {
	if !s.Messages.Enabled() {
		bad(c, "请先在环境变量中配置 Telegram")
		return
	}
	if !s.portalLimit(c, "telegram-admin", 5, 60) {
		return
	}
	ctx := c.Request.Context()
	action := c.Param("action")
	var err error
	result := gin.H{}
	switch action {
	case "check":
		var me telegram.User
		err = s.Messages.Bot.Call(ctx, "getMe", map[string]any{}, &me)
		if err == nil {
			result["username_match"] = strings.EqualFold(me.Username, s.Config.Telegram.Username) && me.ID == s.Messages.BotID()
			result["username"] = me.Username
		}
		if err == nil {
			var info struct {
				URL           string `json:"url"`
				Pending       int    `json:"pending_update_count"`
				LastErrorDate int64  `json:"last_error_date"`
			}
			err = s.Messages.Bot.Call(ctx, "getWebhookInfo", map[string]any{}, &info)
			result["webhook_match"] = info.URL == s.Config.PublicURL+"/api/telegram/webhook"
			result["pending_updates"] = info.Pending
			result["last_error_at"] = info.LastErrorDate
		}
	case "register":
		u, e := url.Parse(s.Config.PublicURL)
		if e != nil || u.Scheme != "https" || (u.Port() != "" && u.Port() != "443" && u.Port() != "80" && u.Port() != "88" && u.Port() != "8443") {
			bad(c, "Webhook 需要公网 HTTPS 地址和 Telegram 支持的端口")
			return
		}
		var me telegram.User
		err = s.Messages.Bot.Call(ctx, "getMe", map[string]any{}, &me)
		if err == nil && (!strings.EqualFold(me.Username, s.Config.Telegram.Username) || me.ID != s.Messages.BotID()) {
			bad(c, "机器人用户名与 Token 不匹配")
			return
		}
		if err == nil {
			commands := []map[string]string{}
			for _, cmd := range []string{"menu", "login", "account", "traffic", "wallet", "orders", "subscription", "status", "logins", "online", "subhistory", "usage", "audit", "rates", "notifications", "unbind", "help", "ping"} {
				commands = append(commands, map[string]string{"command": cmd, "description": cmd})
			}
			err = s.Messages.Bot.Call(ctx, "setMyCommands", map[string]any{"commands": commands, "scope": map[string]string{"type": "all_private_chats"}}, nil)
		}
		if err == nil {
			err = s.Messages.Bot.Call(ctx, "setWebhook", map[string]any{"url": s.Config.PublicURL + "/api/telegram/webhook", "secret_token": s.Config.Telegram.WebhookSecret, "allowed_updates": []string{"message", "edited_message", "callback_query", "chat_member", "my_chat_member", "chat_join_request"}, "drop_pending_updates": false}, nil)
		}
	case "delete":
		err = s.Messages.Bot.Call(ctx, "deleteWebhook", map[string]bool{"drop_pending_updates": false}, nil)
	default:
		bad(c, "不支持的机器人操作")
		return
	}
	if err != nil {
		writeJSON(c, 502, gin.H{"error": "Telegram 操作失败：" + telegram.ErrorCode(err)})
		return
	}
	if err = store.AuditTx(s.Store.DB.WithContext(ctx), adminFrom(c).ID, "telegram."+action, "bot", c.ClientIP()); err != nil {
		fail(c, err)
		return
	}
	result["ok"] = true
	writeJSON(c, 200, result)
}
func (s *Server) telegramGroups(c *gin.Context) {
	var rows []store.TelegramGroup
	if err := s.Store.DB.WithContext(c.Request.Context()).Order("id").Limit(100).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) saveTelegramGroup(c *gin.Context) {
	var row store.TelegramGroup
	if !bind(c, &row) {
		return
	}
	row.ID = 0
	if c.Param("id") != "" {
		id, ok := idFrom(c)
		if !ok {
			return
		}
		row.ID = id
	}
	if err := s.Store.SaveTelegramGroup(c.Request.Context(), row, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) checkTelegramGroup(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	if !s.Messages.Enabled() {
		bad(c, "Telegram 尚未配置")
		return
	}
	var g store.TelegramGroup
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&g, id).Error; err != nil {
		fail(c, err)
		return
	}
	result, err := s.Messages.CheckGroup(c.Request.Context(), g)
	code := ""
	if err != nil {
		code = telegram.ErrorCode(err)
	}
	now := time.Now().UTC()
	if e := s.Store.DB.WithContext(c.Request.Context()).Model(&g).Updates(map[string]any{"last_checked_at": now, "last_error": code}).Error; e != nil {
		fail(c, e)
		return
	}
	if err != nil {
		writeJSON(c, 502, gin.H{"error": "群权限检查失败：" + code})
		return
	}
	writeJSON(c, 200, result)
}
func (s *Server) telegramModeration(c *gin.Context) {
	var rows []store.TelegramModerationLog
	page, size := pagination(c)
	if err := s.Store.DB.WithContext(c.Request.Context()).Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) notificationDeliveries(c *gin.Context) {
	var rows []store.NotificationDelivery
	page, size := pagination(c)
	q := s.Store.DB.WithContext(c.Request.Context())
	if status := c.Query("status"); status != "" {
		q = q.Where("status=?", status)
	}
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) retryDelivery(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&store.NotificationDelivery{}).Where("id=? AND status='failed' AND expires_at>?", id, time.Now().UTC()).Updates(map[string]any{"status": "pending", "attempts": 0, "last_error": "", "next_attempt_at": time.Now().UTC()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return &store.CommerceError{Message: "只能重试未过期的失败任务"}
		}
		return store.AuditTx(tx, adminFrom(c).ID, "notification.retry", fmt.Sprint(id), c.ClientIP())
	})
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) notificationBroadcasts(c *gin.Context) {
	var rows []store.NotificationBroadcast
	if err := s.Store.DB.WithContext(c.Request.Context()).Order("id DESC").Limit(100).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) createNotificationBroadcast(c *gin.Context) {
	var input struct {
		Title     string   `json:"title"`
		Body      string   `json:"body"`
		Audience  string   `json:"audience"`
		NodeID    uint64   `json:"node_id"`
		GroupIDs  []uint64 `json:"group_ids"`
		RequestID string   `json:"request_id"`
	}
	if !bind(c, &input) {
		return
	}
	if err := s.Store.CreateBroadcast(c.Request.Context(), store.NotificationBroadcast{Title: input.Title, Body: input.Body, Audience: input.Audience, NodeID: input.NodeID}, input.GroupIDs, input.RequestID, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
