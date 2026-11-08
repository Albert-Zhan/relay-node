package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TelegramBinding struct {
	LoginEnabled bool      `json:"login_enabled"`
	LoginVersion int64     `gorm:"default:1" json:"-"`
	UserID       uint64    `gorm:"primaryKey" json:"-"`
	TelegramID   int64     `json:"telegram_id"`
	Username     string    `json:"username"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
type TelegramBindToken struct {
	UserID         uint64 `gorm:"primaryKey"`
	TokenHash      string
	SessionID      string
	SessionVersion int64
	MFAVersion     int64
	ExpiresAt      time.Time
}
type TelegramUpdate struct {
	UpdateID  int64 `gorm:"primaryKey"`
	BodyHash  string
	CreatedAt time.Time
}
type TelegramGroup struct {
	ID                  uint64     `json:"id"`
	ChatID              int64      `json:"chat_id"`
	Title               string     `json:"title"`
	Enabled             bool       `json:"enabled"`
	Quiet               bool       `json:"quiet"`
	WelcomeEnabled      bool       `json:"welcome_enabled"`
	WelcomeText         string     `json:"welcome_text"`
	ApproveJoinRequests bool       `json:"approve_join_requests"`
	RequireBinding      bool       `json:"require_binding"`
	RequireActive       bool       `json:"require_active"`
	KickOnUnbind        bool       `json:"kick_on_unbind"`
	KickOnExpired       bool       `json:"kick_on_expired"`
	RejectBots          bool       `json:"reject_bots"`
	DeleteLinks         bool       `json:"delete_links"`
	BlockedTerms        string     `json:"blocked_terms"`
	AdminCommands       bool       `json:"admin_commands"`
	Announcements       bool       `json:"announcements"`
	Version             int64      `json:"version"`
	LastCheckedAt       *time.Time `json:"last_checked_at"`
	LastError           string     `json:"last_error"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}
type TelegramMember struct {
	GroupID     uint64 `gorm:"primaryKey"`
	TelegramID  int64  `gorm:"primaryKey"`
	Status      string
	NextCheckAt time.Time
	UpdatedAt   time.Time
}
type TelegramModerationLog struct {
	ID        uint64    `json:"id"`
	GroupID   uint64    `json:"group_id"`
	ActorID   int64     `json:"actor_id"`
	TargetID  int64     `json:"target_id"`
	Action    string    `json:"action"`
	Outcome   string    `json:"outcome"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) TelegramBinding(ctx context.Context, id uint64) (*TelegramBinding, error) {
	var b TelegramBinding
	err := s.DB.WithContext(ctx).First(&b, "user_id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &b, err
}
func (s *Store) ChangeTelegram(ctx context.Context, id uint64, version int64, sessionID, password, code, action, ip string, now time.Time) (string, error) {
	token := "bind_" + secret.Token()[:48]
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, id, version); err != nil {
			return err
		}
		var a PortalAccount
		if err := tx.First(&a, "user_id = ?", id).Error; err != nil {
			return err
		}
		if len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) != nil {
			return ErrPortalPassword
		}
		if a.TOTPEnabledAt != nil {
			if err := factorTx(tx, s, &a, code, now); err != nil {
				return err
			}
		}
		if action == "unbind" {
			if err := UnbindTelegramTx(tx, id, ip, now); err != nil {
				return err
			}
			token = ""
			return nil
		}
		var current PortalLoginSession
		if err := tx.First(&current, "id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > ?", sessionID, id, now).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&TelegramBinding{}).Where("user_id = ?", id).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return commerceError("请先解绑现有 Telegram 账户")
		}
		if err := tx.Save(&TelegramBindToken{UserID: id, TokenHash: secret.Hash(token), SessionID: sessionID, SessionVersion: version, MFAVersion: a.MFAVersion, ExpiresAt: now.Add(10 * time.Minute)}).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, id, "telegram.bind_request", ip)
	})
	return token, err
}

// Caller serializes the user before taking the token lock; login/session/MFA revisions
// prevent a previously issued deep link from surviving revocation or account changes.
func (s *Store) ConsumeTelegramBindTx(tx *gorm.DB, token string, tgID int64, username string, now time.Time) error {
	if !strings.HasPrefix(token, "bind_") || len(token) != 53 || tgID <= 0 {
		return commerceError("绑定链接无效或已过期")
	}
	var candidate TelegramBindToken
	if err := tx.First(&candidate, "token_hash = ?", secret.Hash(token)).Error; err != nil {
		return err
	}
	if _, err := commerceUser(tx, candidate.UserID, candidate.SessionVersion); err != nil {
		return err
	}
	var current TelegramBindToken
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "user_id = ? AND token_hash = ? AND expires_at > ?", candidate.UserID, secret.Hash(token), now).Error; err != nil {
		return err
	}
	var a PortalAccount
	if err := tx.First(&a, "user_id = ?", current.UserID).Error; err != nil {
		return err
	}
	if a.MFAVersion != current.MFAVersion {
		return ErrFactor
	}
	var n int64
	if err := tx.Model(&PortalLoginSession{}).Where("id = ? AND user_id = ? AND session_version = ? AND revoked_at IS NULL AND expires_at > ?", current.SessionID, current.UserID, current.SessionVersion, now).Count(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return commerceError("绑定来源会话已失效")
	}
	if len(username) > 100 {
		username = ""
	}
	b := TelegramBinding{UserID: current.UserID, TelegramID: tgID, Username: username, CreatedAt: now, UpdatedAt: now}
	if err := tx.Create(&b).Error; err != nil {
		return err
	}
	if err := tx.Delete(&current).Error; err != nil {
		return err
	}
	return PortalAuditTx(tx, current.UserID, "telegram.bind", "telegram")
}
func UnbindTelegramTx(tx *gorm.DB, id uint64, ip string, now time.Time) error {
	if err := tx.Where("user_id = ?", id).Delete(&TelegramBinding{}).Error; err != nil {
		return err
	}
	if err := revokeTelegramLoginTx(tx, id, now); err != nil {
		return err
	}
	if err := tx.Where("user_id = ?", id).Delete(&TelegramBindToken{}).Error; err != nil {
		return err
	}
	if err := tx.Model(&NotificationPreferences{}).Where("user_id = ?", id).Update("telegram_enabled", false).Error; err != nil {
		return err
	}
	if err := tx.Model(&NotificationDelivery{}).Where("user_id = ? AND channel = 'telegram' AND status IN ('pending','sending')", id).Updates(map[string]any{"status": "cancelled", "last_error": "unbound", "lease_token": "", "lease_until": nil}).Error; err != nil {
		return err
	}
	return PortalAuditTx(tx, id, "telegram.unbind", ip)
}
func TelegramEligibleTx(tx *gorm.DB, tgID int64, active bool, now time.Time) (bool, error) {
	var count int64
	q := tx.Table("telegram_bindings b").Joins("JOIN portal_accounts a ON a.user_id=b.user_id").Joins("JOIN users u ON u.id=b.user_id").Where("b.telegram_id = ? AND a.disabled=FALSE AND u.deleted_at IS NULL", tgID)
	if active {
		q = q.Where("u.enabled=TRUE AND (u.expires_at IS NULL OR u.expires_at>?) AND (u.quota=0 OR CAST(u.upload AS DECIMAL(30,0))+u.download<u.quota)", now)
	}
	err := q.Count(&count).Error
	return count > 0, err
}
func (s *Store) SaveTelegramGroup(ctx context.Context, g TelegramGroup, actor uint64, ip string) error {
	g.Title = strings.TrimSpace(g.Title)
	if g.ChatID >= 0 || g.ChatID < -4503599627370495 || g.Title == "" || !validText(g.Title, 150) || !validText(g.WelcomeText, 1500) || !validText(g.BlockedTerms, 3000) || len(strings.Split(g.BlockedTerms, "\n")) > 50 {
		return commerceError("请输入有效的负数群 ID、群名称和群规则（关键词最多 50 行）")
	}
	if g.RequireActive {
		g.RequireBinding = true
	}
	if g.KickOnExpired && !g.RequireActive {
		return commerceError("到期移出需要启用有效服务校验")
	}
	if g.KickOnUnbind && !g.RequireBinding {
		return commerceError("解绑移出需要启用账户绑定校验")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if g.ID > 0 {
			var old TelegramGroup
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, g.ID).Error; err != nil {
				return err
			}
			if old.Version != g.Version {
				return commerceError("群配置已更新，请刷新后重试")
			}
			if old.ChatID != g.ChatID {
				return commerceError("群 ID 不可修改；升级超级群由 Telegram 事件自动迁移")
			}
			g.Version = old.Version + 1
			g.CreatedAt = old.CreatedAt
			g.LastCheckedAt, g.LastError = old.LastCheckedAt, old.LastError
		} else {
			g.Version = 1
			g.CreatedAt = now
			g.LastError = ""
			g.LastCheckedAt = nil
		}
		g.UpdatedAt = now
		if err := tx.Save(&g).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "telegram.group_save", fmt.Sprint(g.ID), ip)
	})
}
