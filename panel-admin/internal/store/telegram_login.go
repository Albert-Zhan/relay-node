package store

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrTelegramLogin = errors.New("Telegram 登录请求无效或已过期，请重新开始")

type TelegramLoginChallenge struct {
	ID               string     `gorm:"primaryKey" json:"-"`
	BrowserHash      string     `json:"-"`
	VerificationCode string     `json:"verification_code"`
	Status           string     `json:"status"`
	IP               string     `json:"-"`
	BrowserLabel     string     `json:"-"`
	UserID           uint64     `json:"-"`
	TelegramID       int64      `json:"-"`
	SessionVersion   int64      `json:"-"`
	MFAVersion       int64      `json:"-"`
	BindingVersion   int64      `json:"-"`
	RequiresMFA      bool       `json:"mfa_required"`
	CreatedAt        time.Time  `json:"-"`
	ExpiresAt        time.Time  `json:"expires_at"`
	ApprovedAt       *time.Time `json:"-"`
	UsedAt           *time.Time `json:"-"`
}

func ValidTelegramLoginID(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil && strings.ToLower(id) == id
}
func validTelegramLoginBrowser(ch TelegramLoginChallenge, hash string) bool {
	return len(hash) == 64 && subtle.ConstantTimeCompare([]byte(ch.BrowserHash), []byte(hash)) == 1
}
func (s *Store) StartTelegramLogin(ctx context.Context, previousID, previousHash, ip, label string, now time.Time) (TelegramLoginChallenge, string, error) {
	secretValue := secret.Token()
	ch := TelegramLoginChallenge{ID: secret.Token()[:32], BrowserHash: secret.Hash("telegram-login-browser:" + secretValue), VerificationCode: strings.ToUpper(secret.Token()[:8]), Status: "pending", IP: ip, BrowserLabel: label, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if ValidTelegramLoginID(previousID) && len(previousHash) == 64 {
			if err := tx.Model(&TelegramLoginChallenge{}).Where("id=? AND browser_hash=? AND status IN ('pending','confirming','approved')", previousID, previousHash).Update("status", "cancelled").Error; err != nil {
				return err
			}
		}
		return tx.Create(&ch).Error
	})
	return ch, secretValue, err
}
func (s *Store) TelegramLoginStatus(ctx context.Context, id, hash string, now time.Time) (TelegramLoginChallenge, error) {
	var ch TelegramLoginChallenge
	if !ValidTelegramLoginID(id) {
		return ch, ErrTelegramLogin
	}
	if err := s.DB.WithContext(ctx).First(&ch, "id=?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ch, ErrTelegramLogin
		}
		return ch, err
	}
	if !validTelegramLoginBrowser(ch, hash) {
		return TelegramLoginChallenge{}, ErrTelegramLogin
	}
	if !ch.ExpiresAt.After(now) && ch.Status != "used" && ch.Status != "cancelled" {
		ch.Status = "expired"
	}
	return ch, nil
}
func (s *Store) CancelTelegramLogin(ctx context.Context, id, hash string) error {
	if !ValidTelegramLoginID(id) || len(hash) != 64 {
		return ErrTelegramLogin
	}
	return s.DB.WithContext(ctx).Model(&TelegramLoginChallenge{}).Where("id=? AND browser_hash=? AND status IN ('pending','confirming','approved')", id, hash).Update("status", "cancelled").Error
}
func revokeTelegramLoginTx(tx *gorm.DB, user uint64, now time.Time) error {
	if err := tx.Model(&TelegramLoginChallenge{}).Where("user_id=? AND status IN ('confirming','approved')", user).Update("status", "cancelled").Error; err != nil {
		return err
	}
	return tx.Model(&PortalLoginSession{}).Where("user_id=? AND auth_method='telegram' AND revoked_at IS NULL", user).Update("revoked_at", now).Error
}
func (s *Store) SetTelegramLogin(ctx context.Context, user uint64, version int64, enabled bool, password, code, ip string, now time.Time) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, user, version); err != nil {
			return err
		}
		var a PortalAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "user_id=?", user).Error; err != nil {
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
		var b TelegramBinding
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, "user_id=?", user).Error; err != nil {
			return err
		}
		if b.LoginEnabled == enabled {
			return nil
		}
		if err := tx.Model(&b).Updates(map[string]any{"login_enabled": enabled, "login_version": gorm.Expr("login_version+1"), "updated_at": now}).Error; err != nil {
			return err
		}
		if !enabled {
			if err := revokeTelegramLoginTx(tx, user, now); err != nil {
				return err
			}
		}
		action := "telegram.login_disable"
		if enabled {
			action = "telegram.login_enable"
		}
		return PortalAuditTx(tx, user, action, ip)
	})
}

// User/account/binding precede the challenge lock in all authorization mutations.
func (s *Store) PrepareTelegramLoginTx(tx *gorm.DB, id string, tgID int64, now time.Time) (TelegramLoginChallenge, error) {
	var ch TelegramLoginChallenge
	if !ValidTelegramLoginID(id) || tgID <= 0 {
		return ch, ErrTelegramLogin
	}
	var b TelegramBinding
	if err := tx.First(&b, "telegram_id=?", tgID).Error; err != nil {
		return ch, err
	}
	if _, err := commerceUser(tx, b.UserID, 0); err != nil {
		return ch, err
	}
	var a PortalAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "user_id=?", b.UserID).Error; err != nil {
		return ch, err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, "user_id=? AND telegram_id=?", b.UserID, tgID).Error; err != nil {
		return ch, err
	}
	if a.Disabled || !b.LoginEnabled {
		return ch, ErrTelegramLogin
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ch, "id=? AND expires_at>?", id, now).Error; err != nil {
		return ch, err
	}
	if ch.Status != "pending" {
		return ch, ErrTelegramLogin
	}
	ch.Status, ch.UserID, ch.TelegramID = "confirming", a.UserID, tgID
	ch.SessionVersion, ch.MFAVersion, ch.BindingVersion = a.SessionVersion, a.MFAVersion, b.LoginVersion
	ch.RequiresMFA = a.TOTPEnabledAt != nil
	return ch, tx.Save(&ch).Error
}
func (s *Store) ApproveTelegramLoginTx(tx *gorm.DB, id string, tgID int64, approve bool, now time.Time) error {
	var candidate TelegramLoginChallenge
	if !ValidTelegramLoginID(id) || tgID <= 0 {
		return ErrTelegramLogin
	}
	if err := tx.First(&candidate, "id=? AND telegram_id=?", id, tgID).Error; err != nil {
		return err
	}
	if _, err := commerceUser(tx, candidate.UserID, candidate.SessionVersion); err != nil {
		return err
	}
	var a PortalAccount
	// Use a current read: the initial candidate lookup may have established an older MVCC snapshot.
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "user_id=?", candidate.UserID).Error; err != nil {
		return err
	}
	var b TelegramBinding
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, "user_id=? AND telegram_id=?", a.UserID, tgID).Error; err != nil {
		return err
	}
	var ch TelegramLoginChallenge
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ch, "id=? AND telegram_id=? AND status='confirming' AND expires_at>?", id, tgID, now).Error; err != nil {
		return err
	}
	if a.MFAVersion != ch.MFAVersion || !b.LoginEnabled || b.LoginVersion != ch.BindingVersion {
		return ErrTelegramLogin
	}
	status := "cancelled"
	if approve {
		status = "approved"
	}
	return tx.Model(&ch).Updates(map[string]any{"status": status, "approved_at": now}).Error
}
func (s *Store) CompleteTelegramLogin(ctx context.Context, id, hash, code string, row PortalLoginSession, now time.Time) (User, PortalAccount, error) {
	var user User
	var account PortalAccount
	candidate, err := s.TelegramLoginStatus(ctx, id, hash, now)
	if err != nil {
		return user, account, err
	}
	if candidate.Status != "approved" || candidate.UserID == 0 {
		return user, account, ErrTelegramLogin
	}
	err = s.commerceTx(ctx, func(tx *gorm.DB) error {
		var e error
		user, e = commerceUser(tx, candidate.UserID, candidate.SessionVersion)
		if e != nil {
			return e
		}
		if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id=?", user.ID).Error; e != nil {
			return e
		}
		var b TelegramBinding
		if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, "user_id=? AND telegram_id=?", user.ID, candidate.TelegramID).Error; e != nil {
			return e
		}
		var ch TelegramLoginChallenge
		if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ch, "id=? AND status='approved' AND expires_at>?", id, now).Error; e != nil {
			return e
		}
		if !validTelegramLoginBrowser(ch, hash) || account.MFAVersion != ch.MFAVersion || !b.LoginEnabled || b.LoginVersion != ch.BindingVersion || ch.TelegramID != b.TelegramID {
			return ErrTelegramLogin
		}
		if account.TOTPEnabledAt != nil {
			if e = factorTx(tx, s, &account, code, now); e != nil {
				return e
			}
		}
		row.UserID, row.SessionVersion, row.AuthMethod = user.ID, account.SessionVersion, "telegram"
		if e = createPortalSessionTx(tx, row); e != nil {
			return e
		}
		if e = tx.Model(&ch).Updates(map[string]any{"status": "used", "used_at": now}).Error; e != nil {
			return e
		}
		return PortalAuditTx(tx, user.ID, "account.telegram_login", row.IP)
	})
	return user, account, err
}
