package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrFactor = errors.New("动态验证码无效、已使用或恢复码不可用")

type PortalLoginSession struct {
	AuthMethod     string     `gorm:"default:password" json:"auth_method"`
	ID             string     `gorm:"primaryKey" json:"id"`
	UserID         uint64     `json:"-"`
	SessionVersion int64      `json:"-"`
	IP             string     `json:"ip"`
	UserAgent      string     `json:"user_agent"`
	CreatedAt      time.Time  `json:"created_at"`
	LastSeenAt     time.Time  `json:"last_seen_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at"`
	Current        bool       `gorm:"-" json:"current"`
}
type PortalRecoveryCode struct {
	UserID   uint64 `gorm:"primaryKey"`
	CodeHash string `gorm:"primaryKey"`
	UsedAt   *time.Time
}

func factorTx(tx *gorm.DB, s *Store, a *PortalAccount, code string, now time.Time) error {
	if a.TOTPEnabledAt == nil {
		return ErrFactor
	}
	value, err := s.Box.Open(a.TOTPCipher, fmt.Sprintf("portal.totp.v1:%d", a.UserID))
	if err != nil {
		return err
	}
	if step, ok := otp.Verify(string(value), code, now, a.TOTPLastStep); ok {
		a.TOTPLastStep = step
		return tx.Model(a).Update("totp_last_step", step).Error
	}
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	if len(normalized) != 24 {
		return ErrFactor
	}
	hash := secret.Hash(fmt.Sprintf("recovery:%d:%s", a.UserID, normalized))
	r := tx.Model(&PortalRecoveryCode{}).Where("user_id = ? AND code_hash = ? AND used_at IS NULL", a.UserID, hash).Update("used_at", now)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrFactor
	}
	return nil
}

// The password was checked against expectedHash before entering this transaction.
// Bind the factor proof to both password/session and MFA configuration revisions.
func (s *Store) PortalLoginFactor(ctx context.Context, id uint64, version int64, expectedHash, code string, now time.Time) (int64, bool, error) {
	var revision int64
	var verified bool
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, id, version); err != nil {
			return err
		}
		var a PortalAccount
		if err := tx.First(&a, "user_id = ?", id).Error; err != nil {
			return err
		}
		if a.PasswordHash != expectedHash {
			return ErrPortalPassword
		}
		revision = a.MFAVersion
		verified = a.TOTPEnabledAt != nil
		if verified {
			return factorTx(tx, s, &a, code, now)
		}
		return nil
	})
	return revision, verified, err
}
func (s *Store) CreatePortalSession(ctx context.Context, row PortalLoginSession, mfaRevision int64, factorVerified bool) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, row.UserID, row.SessionVersion); err != nil {
			return err
		}
		var a PortalAccount
		if err := tx.First(&a, "user_id = ?", row.UserID).Error; err != nil {
			return err
		}
		if a.MFAVersion != mfaRevision || (a.TOTPEnabledAt != nil && !factorVerified) {
			return ErrFactor
		}
		return createPortalSessionTx(tx, row)
	})
}
func createPortalSessionTx(tx *gorm.DB, row PortalLoginSession) error {
	var old []PortalLoginSession
	if err := tx.Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", row.UserID, row.CreatedAt).Order("created_at DESC,id DESC").Offset(24).Limit(100).Find(&old).Error; err != nil {
		return err
	}
	for _, r := range old {
		if err := tx.Model(&r).Update("revoked_at", row.CreatedAt).Error; err != nil {
			return err
		}
	}
	if err := tx.Create(&row).Error; err != nil {
		return err
	}
	return PortalAuditTx(tx, row.UserID, "account.login", row.IP)
}
func (s *Store) RevokePortalSessions(ctx context.Context, id uint64, version int64, current, target, ip string, now time.Time) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, id, version); err != nil {
			return err
		}
		var session PortalLoginSession
		if err := tx.First(&session, "id = ? AND user_id = ? AND revoked_at IS NULL AND expires_at > ?", current, id, now).Error; err != nil {
			return err
		}
		q := tx.Model(&PortalLoginSession{}).Where("user_id = ? AND session_version = ? AND revoked_at IS NULL", id, version)
		action := "account.session_revoke"
		if target == "others" {
			q = q.Where("id != ?", current)
			action = "account.sessions_others"
		} else {
			q = q.Where("id = ?", target)
		}
		if err := q.Update("revoked_at", now).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, id, action, ip)
	})
}
func (s *Store) ChangeMFA(ctx context.Context, id uint64, version int64, current, password, code, action, setup, ip string, now time.Time) ([]string, error) {
	var codes []string
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		codes = nil
		if _, err := commerceUser(tx, id, version); err != nil {
			return err
		}
		var a PortalAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "user_id = ?", id).Error; err != nil {
			return err
		}
		if len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) != nil {
			return ErrPortalPassword
		}
		if action == "enable" {
			if a.TOTPEnabledAt != nil || setup == "" {
				return ErrFactor
			}
			step, ok := otp.Verify(setup, code, now, -1)
			if !ok {
				return ErrFactor
			}
			a.TOTPCipher = s.Box.Seal([]byte(setup), fmt.Sprintf("portal.totp.v1:%d", id))
			a.TOTPEnabledAt = &now
			a.TOTPLastStep = step
		} else {
			if err := factorTx(tx, s, &a, code, now); err != nil {
				return err
			}
		}
		if action == "disable" {
			a.TOTPCipher = nil
			a.TOTPEnabledAt = nil
			a.TOTPLastStep = -1
		} else if action != "enable" && action != "recovery" {
			return ErrFactor
		}
		if err := tx.Where("user_id = ?", id).Delete(&PortalRecoveryCode{}).Error; err != nil {
			return err
		}
		if action != "disable" {
			for range 10 {
				raw := secret.Token()[:24]
				codes = append(codes, raw[:6]+"-"+raw[6:12]+"-"+raw[12:18]+"-"+raw[18:])
				if err := tx.Create(&PortalRecoveryCode{UserID: id, CodeHash: secret.Hash(fmt.Sprintf("recovery:%d:%s", id, raw))}).Error; err != nil {
					return err
				}
			}
		}
		a.MFAVersion++
		if err := tx.Save(&a).Error; err != nil {
			return err
		}
		if err := tx.Model(&PortalLoginSession{}).Where("user_id = ? AND id != ? AND revoked_at IS NULL", id, current).Update("revoked_at", now).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, id, "account.mfa_"+action, ip)
	})
	return codes, err
}
func (s *Store) ResetPortalMFA(ctx context.Context, id, actor uint64, note, ip string) error {
	if strings.TrimSpace(note) == "" || !validText(note, 500) {
		return commerceError("请填写重置双重认证的核对说明")
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, id, 0); err != nil {
			return err
		}
		if err := tx.Model(&PortalAccount{}).Where("user_id = ?", id).Updates(map[string]any{"totp_cipher": nil, "totp_enabled_at": nil, "totp_last_step": -1, "session_version": gorm.Expr("session_version + 1"), "mfa_version": gorm.Expr("mfa_version + 1")}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", id).Delete(&PortalRecoveryCode{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&PortalLoginSession{}).Where("user_id = ? AND revoked_at IS NULL", id).Update("revoked_at", time.Now().UTC()).Error; err != nil {
			return err
		}
		if err := tx.Table("mfa_reset_logs").Create(map[string]any{"user_id": id, "admin_id": actor, "note": note, "ip": ip, "created_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "user.mfa_reset", fmt.Sprint(id), ip)
	})
}

func (s *Store) SavePortalNameTx(tx *gorm.DB, id uint64, version int64, name, ip string) error {
	if _, err := commerceUser(tx, id, version); err != nil {
		return err
	}
	if err := tx.Model(&User{}).Where("id = ?", id).Update("name", name).Error; err != nil {
		return err
	}
	return PortalAuditTx(tx, id, "account.profile", ip)
}
