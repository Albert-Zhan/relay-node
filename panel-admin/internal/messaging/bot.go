package messaging

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var commandRate = redis.NewScript(`local n=redis.call('INCR',KEYS[1]);if n==1 then redis.call('EXPIRE',KEYS[1],60) end;return n`)

func Command(text, username string) (string, string) {
	parts := strings.Fields(text)
	if len(parts) == 0 || !strings.HasPrefix(parts[0], "/") {
		return "", ""
	}
	name := strings.TrimPrefix(parts[0], "/")
	if at := strings.IndexByte(name, '@'); at >= 0 {
		if !strings.EqualFold(name[at+1:], username) {
			return "", ""
		}
		name = name[:at]
	}
	return strings.ToLower(name), strings.Join(parts[1:], " ")
}
func (m *Manager) HandleUpdate(ctx context.Context, u telegram.Update, bodyHash string, now time.Time) error {
	if u.ID < 0 {
		return errors.New("invalid update id")
	}
	return m.Store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		inserted := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&store.TelegramUpdate{UpdateID: u.ID, BodyHash: bodyHash, CreatedAt: now})
		if inserted.Error != nil {
			return inserted.Error
		}
		if inserted.RowsAffected == 0 {
			return nil
		}
		if u.Callback != nil {
			return m.loginCallback(tx, u.ID, *u.Callback, now)
		}
		if u.Join != nil {
			return m.groupJoin(tx, u.ID, u.Join.Chat, u.Join.From, true, now)
		}
		if u.Member != nil {
			member := u.Member
			var g store.TelegramGroup
			if err := tx.First(&g, "chat_id=? AND enabled=TRUE", member.Chat.ID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			} else if err != nil {
				return err
			}
			if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.Assignments(map[string]any{"status": member.New.Status, "next_check_at": now.Add(5 * time.Minute), "updated_at": now})}).Create(&store.TelegramMember{GroupID: g.ID, TelegramID: member.New.User.ID, Status: member.New.Status, NextCheckAt: now.Add(5 * time.Minute), UpdatedAt: now}).Error; err != nil {
				return err
			}
			if member.New.Status == "member" && (member.Old.Status == "left" || member.Old.Status == "kicked") {
				return m.groupJoin(tx, u.ID, member.Chat, member.New.User, false, now)
			}
			return nil
		}
		if u.Self != nil {
			if u.Self.New.Status != "left" && u.Self.New.Status != "kicked" {
				var count int64
				if err := tx.Model(&store.TelegramGroup{}).Where("chat_id=? AND enabled=TRUE", u.Self.Chat.ID).Count(&count).Error; err != nil {
					return err
				}
				if count == 0 && u.Self.Chat.ID < 0 {
					return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{Channel: "telegram", Action: "leave", TelegramID: u.Self.Chat.ID, DedupeKey: fmt.Sprintf("update:%d:leave", u.ID), Priority: 0}, nil)
				}
			}
			return nil
		}
		msg := u.Message
		if msg == nil {
			msg = u.Edited
		}
		if msg == nil {
			return nil
		}
		if msg.Chat.Type != "private" {
			return m.groupMessage(tx, u.ID, *msg, now)
		}
		if msg.From == nil || msg.From.IsBot || msg.From.ID <= 0 || msg.Chat.ID != msg.From.ID || u.Edited != nil {
			return nil
		}
		cmd, arg := Command(msg.Text, m.Config.Telegram.Username)
		if cmd == "" {
			return nil
		}
		n, err := commandRate.Run(ctx, m.Redis, []string{fmt.Sprintf("%s:tg:command:%d", m.Config.RedisPrefix, msg.From.ID)}).Int()
		if err != nil {
			return err
		}
		if n > 10 {
			return nil
		}
		p := Payload{Command: cmd}
		id := msg.From.ID
		key := fmt.Sprintf("update:%d:reply", u.ID)
		if cmd == "login" && arg != "" {
			return m.loginCode(tx, u.ID, id, arg, now)
		}
		if cmd == "start" && strings.HasPrefix(arg, "login_") {
			if msg.Date > 0 && (now.Unix()-msg.Date > 300 || msg.Date > now.Unix()+60) {
				return nil
			}
			return m.loginRequest(tx, u.ID, id, strings.TrimPrefix(arg, "login_"), now)
		}
		if cmd == "start" && strings.HasPrefix(arg, "bind_") {
			if err = tx.SavePoint("telegram_bind").Error; err != nil {
				return err
			}
			err = m.Store.ConsumeTelegramBindTx(tx, arg, id, msg.From.Username, now)
			if err != nil {
				if e := tx.RollbackTo("telegram_bind").Error; e != nil {
					return e
				}
				p.Text = "绑定链接无效、已使用，或账户已绑定其他 Telegram。请回到用户中心重新操作。"
			} else {
				p.Text = "绑定成功。请在用户中心开启 Telegram 通知并设置消息偏好。"
			}
			p.Command = ""
		} else if cmd == "unbind" && arg == "confirm" {
			var b store.TelegramBinding
			err = tx.First(&b, "telegram_id=?", id).Error
			if err == nil {
				var account store.PortalAccount
				var user store.User
				if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, b.UserID).Error; err != nil {
					return err
				}
				if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id=?", b.UserID).Error; err != nil {
					return err
				}
				if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, "user_id=? AND telegram_id=?", b.UserID, id).Error; err == nil {
					err = store.UnbindTelegramTx(tx, b.UserID, "telegram", now)
				}
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			p.Command = ""
			p.Text = "Telegram 绑定已解除，后续通知已关闭。"
		}
		return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{Channel: "telegram", TelegramID: id, Action: "private", DedupeKey: key, Priority: 5}, p)
	})
}
func (m *Manager) deliverPrivate(ctx context.Context, row store.NotificationDelivery, p Payload, now time.Time) error {
	if p.Text != "" {
		return m.send(ctx, row.TelegramID, p.Text, nil)
	}
	keyboard := map[string]any{"keyboard": [][]string{{"/account", "/traffic", "/wallet"}, {"/orders", "/subscription", "/status"}, {"/login", "/logins", "/online"}, {"/subhistory", "/usage", "/audit"}, {"/rates", "/notifications", "/help"}}, "resize_keyboard": true}
	base := m.Config.PublicURL + "/user"
	text := ""
	switch p.Command {
	case "login":
		text = "使用 Telegram 登录网站：" + m.Config.PublicURL + "/login?telegram=1\n在网站发起登录并核对机器人私聊中的核对码。需要先在用户中心开启 Telegram 登录；双重认证仍需验证。"
	case "start", "menu", "help":
		text = "可用命令：\n/login 登录网站\n/account 账户概况\n/traffic 流量与到期时间\n/wallet 余额\n/orders 最近订单\n/subscription 订阅\n/status 节点状态\n/logins 最近成功登录\n/online 在线连接快照\n/subhistory 订阅更新历史\n/usage 昨日用量\n/audit 本人审计命中\n/rates 当前倍率\n/notifications 消息设置\n/unbind 解绑\n/ping 连通检查\n\n账户绑定与安全设置：" + base + "#/notifications"
	case "ping":
		text = "Pong：机器人在线。"
	case "notifications":
		text = "在用户中心设置站内消息、邮件和 Telegram 通知：" + base + "#/notifications"
	case "unbind":
		text = "解绑后将停止 Telegram 通知，部分群组可能按群规则移出。确认解绑请发送：\n/unbind confirm\n\n也可在用户中心操作：" + base + "#/notifications"
	default:
		db := m.Store.DB.WithContext(ctx)
		var b store.TelegramBinding
		var a store.PortalAccount
		var user store.User
		if err := db.First(&b, "telegram_id=?", row.TelegramID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return m.send(ctx, row.TelegramID, "请先在用户中心绑定账户："+base+"#/notifications", nil)
			}
			return err
		}
		if err := db.First(&a, "user_id=? AND disabled=FALSE", b.UserID).Error; err != nil {
			return err
		}
		if err := db.First(&user, "id=? AND deleted_at IS NULL", b.UserID).Error; err != nil {
			return err
		}
		end := "不限时"
		if user.ExpiresAt != nil {
			end = user.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
		}
		switch p.Command {
		case "logins", "sessions", "online", "subhistory", "subscription_history", "usage", "daily", "audit", "rates", "status":
			var err error
			text, err = m.privateActivity(ctx, p.Command, user, now)
			if err != nil {
				return err
			}
		case "account", "my":
			text = "账户：" + user.Name + "\n到期：" + end + "\n用户中心：" + base
		case "traffic":
			quota := fmt.Sprintf("%.2f GiB", float64(user.Quota)/(1<<30))
			if user.Quota == 0 {
				quota = "不限量"
			}
			text = fmt.Sprintf("已用：%.2f GiB\n总额：%s\n到期：%s", float64(user.Upload+user.Download)/(1<<30), quota, end)
		case "wallet":
			var w store.Wallet
			err := db.First(&w, "user_id=?", b.UserID).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			text = fmt.Sprintf("余额：CNY %.2f\n余额明细：%s#/wallet", float64(w.Balance)/100, base)
		case "orders":
			var orders []store.CommerceOrder
			if err := db.Where("user_id=?", b.UserID).Order("id DESC").Limit(5).Find(&orders).Error; err != nil {
				return err
			}
			text = "最近订单"
			for _, o := range orders {
				text += fmt.Sprintf("\n%s｜%s｜CNY %.2f｜%s", o.Number, o.ProductName, float64(o.Amount)/100, o.Status)
			}
			if len(orders) == 0 {
				text += "：暂无"
			}
			text += "\n" + base + "#/orders"
		case "subscription":
			prefs, err := m.Store.NotificationPrefs(ctx, b.UserID)
			if err != nil {
				return err
			}
			text = "订阅管理：" + base + "#/subscription"
			if prefs.BotSubscription {
				var sub store.UserSubscription
				err = db.First(&sub, "user_id=? AND enabled=TRUE", b.UserID).Error
				if err == nil {
					token, e := m.Store.SubscriptionToken(sub)
					if e != nil {
						return e
					}
					text = "订阅地址（请勿转发）：\n" + m.Config.PublicURL + "/sub/" + token
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
		default:
			text = "命令未识别，请发送 /help 查看菜单。"
		}
	}
	return m.send(ctx, row.TelegramID, text, keyboard)
}
func (m *Manager) queueGroup(tx *gorm.DB, g store.TelegramGroup, action string, p Payload, key string, now time.Time) error {
	p.Version = g.Version
	return m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{GroupID: g.ID, TelegramID: g.ChatID, Channel: "telegram", Action: action, DedupeKey: key, Priority: 5, ExpiresAt: now.Add(10 * time.Minute)}, p)
}
func (m *Manager) groupJoin(tx *gorm.DB, update int64, chat telegram.Chat, user telegram.User, request bool, now time.Time) error {
	var g store.TelegramGroup
	if err := tx.First(&g, "chat_id=? AND enabled=TRUE", chat.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if user.ID == m.BotID() {
		return nil
	}
	if request && !g.ApproveJoinRequests {
		return nil
	}
	action := "policy"
	if request {
		action = "join_request"
	}
	if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.Assignments(map[string]any{"status": "member", "next_check_at": now.Add(5 * time.Minute), "updated_at": now})}).Create(&store.TelegramMember{GroupID: g.ID, TelegramID: user.ID, Status: "member", NextCheckAt: now.Add(5 * time.Minute), UpdatedAt: now}).Error; err != nil {
		return err
	}
	if !request && !g.RequireBinding && !g.RequireActive && !g.RejectBots && !g.WelcomeEnabled {
		return nil
	}
	return m.queueGroup(tx, g, action, Payload{TargetID: user.ID, IsBot: user.IsBot, Admission: true}, fmt.Sprintf("update:%d:join:%d", update, user.ID), now)
}
func (m *Manager) groupMessage(tx *gorm.DB, update int64, msg telegram.Message, now time.Time) error {
	if msg.Chat.ID >= 0 {
		return nil
	}
	// Telegram supplies migration events signed by the webhook secret. Retain the
	// stable group ID so pending jobs resolve the new chat ID at delivery time.
	if msg.MigrateTo < 0 {
		return tx.Model(&store.TelegramGroup{}).Where("chat_id=?", msg.Chat.ID).Update("chat_id", msg.MigrateTo).Error
	}
	if msg.MigrateFrom < 0 {
		return tx.Model(&store.TelegramGroup{}).Where("chat_id=?", msg.MigrateFrom).Update("chat_id", msg.Chat.ID).Error
	}
	if msg.Date > 0 && now.Unix()-msg.Date > 600 {
		return nil
	}
	var g store.TelegramGroup
	if err := tx.First(&g, "chat_id=? AND enabled=TRUE", msg.Chat.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	for _, user := range msg.NewMembers {
		if err := m.groupJoin(tx, update, msg.Chat, user, false, now); err != nil {
			return err
		}
	}
	if msg.LeftMember != nil {
		return tx.Model(&store.TelegramMember{}).Where("group_id=? AND telegram_id=?", g.ID, msg.LeftMember.ID).Update("status", "left").Error
	}
	if msg.From == nil || msg.From.IsBot || msg.SenderChat != nil {
		return nil
	}
	cmd, arg := Command(msg.Text, m.Config.Telegram.Username)
	if g.AdminCommands && (cmd == "kick" || cmd == "ban" || cmd == "unban" || cmd == "mute" || cmd == "unmute" || cmd == "pin" || cmd == "unpin") {
		for _, scope := range []string{fmt.Sprintf("group-admin:%d", g.ID), fmt.Sprintf("group-admin:%d:%d", g.ID, msg.From.ID)} {
			n, err := commandRate.Run(tx.Statement.Context, m.Redis, []string{m.Config.RedisPrefix + ":tg:" + scope}).Int()
			if err != nil {
				return err
			}
			if n > 20 {
				return nil
			}
		}
		p := Payload{ActorID: msg.From.ID, Command: cmd}
		if msg.Reply != nil {
			p.MessageID = msg.Reply.ID
			if msg.Reply.From != nil {
				p.TargetID = msg.Reply.From.ID
			}
		}
		if p.TargetID == 0 && cmd != "pin" && cmd != "unpin" {
			id, _ := strconv.ParseInt(arg, 10, 64)
			p.TargetID = id
		}
		if cmd == "mute" {
			mins := 60
			if msg.Reply != nil && arg != "" {
				if v, e := strconv.Atoi(arg); e == nil {
					mins = v
				}
			}
			if mins < 1 || mins > 10080 {
				return nil
			}
			p.Until = now.Add(time.Duration(mins) * time.Minute).Unix()
		}
		if (cmd == "pin" || cmd == "unpin") && p.MessageID <= 0 {
			return nil
		}
		if p.TargetID <= 0 && cmd != "pin" && cmd != "unpin" {
			return nil
		}
		return m.queueGroup(tx, g, "moderate", p, fmt.Sprintf("update:%d:moderate", update), now)
	}
	bad := false
	if g.DeleteLinks {
		for _, e := range append(msg.Entities, msg.CaptionEntities...) {
			if e.Type == "url" || e.Type == "text_link" {
				bad = true
			}
		}
		lower := strings.ToLower(msg.Text + " " + msg.Caption)
		bad = bad || strings.Contains(lower, "http://") || strings.Contains(lower, "https://") || strings.Contains(lower, "t.me/")
	}
	for _, term := range strings.Split(g.BlockedTerms, "\n") {
		term = strings.TrimSpace(term)
		if term != "" && strings.Contains(strings.ToLower(msg.Text+" "+msg.Caption), strings.ToLower(term)) {
			bad = true
		}
	}
	if bad {
		return m.queueGroup(tx, g, "delete", Payload{ActorID: msg.From.ID, TargetID: msg.From.ID, MessageID: msg.ID}, fmt.Sprintf("update:%d:delete", update), now)
	}
	if cmd != "" && !g.Quiet {
		n, err := commandRate.Run(tx.Statement.Context, m.Redis, []string{fmt.Sprintf("%s:tg:group-command:%d", m.Config.RedisPrefix, msg.Chat.ID)}).Int()
		if err != nil {
			return err
		}
		if n <= 3 {
			return m.queueGroup(tx, g, "public_help", Payload{}, fmt.Sprintf("update:%d:help", update), now)
		}
	}
	return nil
}
