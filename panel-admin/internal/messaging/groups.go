package messaging

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
)

func (m *Manager) member(ctx context.Context, chat, user int64) (telegram.Member, error) {
	var result telegram.Member
	err := m.Bot.Call(ctx, "getChatMember", map[string]any{"chat_id": chat, "user_id": user}, &result)
	return result, err
}
func (m *Manager) deliverGroup(ctx context.Context, row store.NotificationDelivery, p Payload, now time.Time) (err error) {
	db := m.Store.DB.WithContext(ctx)
	var g store.TelegramGroup
	if err = db.First(&g, row.GroupID).Error; err != nil {
		return err
	}
	if !g.Enabled || g.Version != p.Version {
		return errCancel
	}
	// Persist one result per attempt without message content, secrets or Telegram descriptions.
	defer func() {
		outcome, reason := "success", ""
		if errors.Is(err, errCancel) {
			outcome, reason = "skipped", "policy_or_permissions"
		} else if err != nil {
			outcome, reason = "failed", telegram.ErrorCode(err)
		}
		e := db.Create(&store.TelegramModerationLog{GroupID: g.ID, ActorID: p.ActorID, TargetID: p.TargetID, Action: row.Action + ":" + p.Command, Outcome: outcome, Reason: reason, CreatedAt: now}).Error
		if e != nil && err == nil {
			err = e
		}
	}()
	if row.Action == "announcement" {
		if !g.Announcements {
			return errCancel
		}
		return m.send(ctx, g.ChatID, p.Text, nil)
	}
	if row.Action == "public_help" {
		if g.Quiet {
			return errCancel
		}
		return m.send(ctx, g.ChatID, "账户和订阅查询请私聊机器人：https://t.me/"+m.Config.Telegram.Username, nil)
	}
	bot, err := m.member(ctx, g.ChatID, m.BotID())
	if err != nil {
		return err
	}
	if !bot.Admin() {
		return errCancel
	}
	input := map[string]any{"chat_id": g.ChatID, "user_id": p.TargetID}
	if row.Action == "join_request" {
		if !g.ApproveJoinRequests || !bot.CanInvite {
			return errCancel
		}
		eligible := true
		if g.RequireBinding || g.RequireActive {
			eligible, err = store.TelegramEligibleTx(db, p.TargetID, g.RequireActive, now)
			if err != nil {
				return err
			}
		}
		if p.IsBot && g.RejectBots {
			eligible = false
		}
		method := "approveChatJoinRequest"
		if !eligible {
			method = "declineChatJoinRequest"
		}
		p.Command = method
		if err = m.Bot.Call(ctx, method, input, nil); err != nil {
			return err
		}
		if eligible && g.WelcomeEnabled {
			return m.sendWelcome(ctx, g)
		}
		return nil
	}
	if row.Action == "moderate" {
		if !g.AdminCommands {
			return errCancel
		}
		actor, e := m.member(ctx, g.ChatID, p.ActorID)
		if e != nil {
			return e
		}
		if !actor.Admin() {
			return errCancel
		}
		if p.Command == "pin" || p.Command == "unpin" {
			if !bot.CanPin || (actor.Status != "creator" && !actor.CanPin) {
				return errCancel
			}
			method := "pinChatMessage"
			if p.Command == "unpin" {
				method = "unpinChatMessage"
			}
			params := map[string]any{"chat_id": g.ChatID, "message_id": p.MessageID}
			if p.Command == "pin" {
				params["disable_notification"] = true
			}
			return m.Bot.Call(ctx, method, params, nil)
		}
		if !bot.CanRestrict || (actor.Status != "creator" && !actor.CanRestrict) {
			return errCancel
		}
	}
	if p.TargetID <= 0 || p.TargetID == m.BotID() {
		return errCancel
	}
	target, err := m.member(ctx, g.ChatID, p.TargetID)
	if err != nil {
		return err
	}
	if target.Admin() {
		return errCancel
	}
	switch row.Action {
	case "delete":
		if !bot.CanDelete {
			return errCancel
		}
		return m.Bot.Call(ctx, "deleteMessage", map[string]any{"chat_id": g.ChatID, "message_id": p.MessageID}, nil)
	case "policy":
		if target.Status == "left" || target.Status == "kicked" {
			return db.Model(&store.TelegramMember{}).Where("group_id=? AND telegram_id=?", g.ID, p.TargetID).Update("status", target.Status).Error
		}
		remove := false
		if p.Admission {
			if g.RequireBinding || g.RequireActive {
				eligible, e := store.TelegramEligibleTx(db, p.TargetID, g.RequireActive, now)
				if e != nil {
					return e
				}
				remove = !eligible
			}
			remove = remove || (g.RejectBots && target.User.IsBot)
		} else {
			if g.KickOnUnbind {
				eligible, e := store.TelegramEligibleTx(db, p.TargetID, false, now)
				if e != nil {
					return e
				}
				remove = !eligible
			}
			if !remove && g.KickOnExpired {
				eligible, e := store.TelegramEligibleTx(db, p.TargetID, true, now)
				if e != nil {
					return e
				}
				remove = !eligible
			}
		}
		if !remove {
			if p.Admission && g.WelcomeEnabled {
				return m.sendWelcome(ctx, g)
			}
			return errCancel
		}
		if !bot.CanRestrict {
			return errCancel
		}
		if err = m.kick(ctx, g.ChatID, p.TargetID); err != nil {
			return err
		}
		return db.Model(&store.TelegramMember{}).Where("group_id=? AND telegram_id=?", g.ID, p.TargetID).Update("status", "left").Error
	case "moderate":
		switch p.Command {
		case "kick":
			return m.kick(ctx, g.ChatID, p.TargetID)
		case "ban":
			return m.Bot.Call(ctx, "banChatMember", input, nil)
		case "unban":
			input["only_if_banned"] = true
			return m.Bot.Call(ctx, "unbanChatMember", input, nil)
		case "mute":
			if p.Until <= now.Add(30*time.Second).Unix() {
				return errCancel
			}
			input["permissions"] = map[string]bool{"can_send_messages": false}
			input["until_date"] = p.Until
			input["use_independent_chat_permissions"] = true
			return m.Bot.Call(ctx, "restrictChatMember", input, nil)
		case "unmute":
			var chat telegram.Chat
			if err = m.Bot.Call(ctx, "getChat", map[string]any{"chat_id": g.ChatID}, &chat); err != nil {
				return err
			}
			if len(chat.Permissions) == 0 {
				return errCancel
			}
			input["permissions"] = chat.Permissions
			input["use_independent_chat_permissions"] = true
			return m.Bot.Call(ctx, "restrictChatMember", input, nil)
		}
	}
	return errCancel
}
func (m *Manager) sendWelcome(ctx context.Context, g store.TelegramGroup) error {
	text := g.WelcomeText
	if text == "" {
		text = "欢迎加入。账户、流量和订阅查询请私聊机器人。"
	}
	return m.send(ctx, g.ChatID, text, nil)
}
func (m *Manager) kick(ctx context.Context, chat, user int64) error {
	input := map[string]any{"chat_id": chat, "user_id": user, "until_date": time.Now().Add(time.Minute).Unix()}
	if err := m.Bot.Call(ctx, "banChatMember", input, nil); err != nil {
		return err
	}
	delete(input, "until_date")
	input["only_if_banned"] = true
	return m.Bot.Call(ctx, "unbanChatMember", input, nil)
}
func (m *Manager) CheckGroup(ctx context.Context, g store.TelegramGroup) (map[string]any, error) {
	var chat telegram.Chat
	if err := m.Bot.Call(ctx, "getChat", map[string]any{"chat_id": g.ChatID}, &chat); err != nil {
		return nil, err
	}
	if chat.Type != "group" && chat.Type != "supergroup" {
		return nil, fmt.Errorf("configured chat is not a group")
	}
	member, err := m.member(ctx, g.ChatID, m.BotID())
	if err != nil {
		return nil, err
	}
	return map[string]any{"administrator": member.Admin(), "restrict_members": member.CanRestrict, "invite_users": member.CanInvite, "delete_messages": member.CanDelete, "pin_messages": member.CanPin, "title": chat.Title}, nil
}
