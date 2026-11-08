package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AdminRecoveryCode struct {
	AdminID  uint64 `gorm:"primaryKey"`
	CodeHash string `gorm:"primaryKey"`
	UsedAt   *time.Time
}
type AdminLoginSession struct {
	ID             string `gorm:"primaryKey"`
	AdminID        uint64
	SessionVersion int
	CreatedAt      time.Time
	ExpiresAt      time.Time
	RevokedAt      *time.Time
}

func (s *Store) adminFactorTx(tx *gorm.DB, a *Admin, code string, now time.Time) error {
	if a.TOTPEnabledAt == nil {
		return ErrFactor
	}
	value, err := s.Box.Open(a.TOTPCipher, fmt.Sprintf("admin.totp.v1:%d", a.ID))
	if err != nil {
		return err
	}
	if step, ok := otp.Verify(string(value), code, now, a.TOTPLastStep); ok {
		a.TOTPLastStep = step
		return tx.Model(a).Update("totp_last_step", step).Error
	}
	raw := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	if len(raw) != 24 {
		return ErrFactor
	}
	r := tx.Model(&AdminRecoveryCode{}).Where("admin_id=? AND code_hash=? AND used_at IS NULL", a.ID, secret.Hash(fmt.Sprintf("admin-recovery:%d:%s", a.ID, raw))).Update("used_at", now)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrFactor
	}
	return nil
}

// Password and factor checks are bound to the same locked revision as session creation.
func (s *Store) CreateAdminSession(ctx context.Context, row AdminLoginSession, revision int64, passwordHash, code, ip string) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		var a Admin
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, row.AdminID).Error; err != nil {
			return err
		}
		if a.SessionVersion != row.SessionVersion || a.PasswordHash != passwordHash || a.MFAVersion != revision {
			return ErrPortalPassword
		}
		if a.TOTPEnabledAt != nil {
			if err := s.adminFactorTx(tx, &a, code, row.CreatedAt); err != nil {
				return err
			}
		}
		var old []AdminLoginSession
		if err := tx.Where("admin_id=? AND revoked_at IS NULL AND expires_at>?", a.ID, row.CreatedAt).Order("created_at DESC,id DESC").Offset(24).Limit(100).Find(&old).Error; err != nil {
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
		return AuditTx(tx, a.ID, "admin.login", "session", ip)
	})
}
func (s *Store) ChangeAdminMFA(ctx context.Context, id uint64, version int, revision int64, current, password, code, action, setup, ip string, now time.Time) ([]string, error) {
	var codes []string
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		codes = nil
		var a Admin
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, id).Error; err != nil {
			return err
		}
		if a.SessionVersion != version || a.MFAVersion != revision || len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) != nil {
			return ErrPortalPassword
		}
		var session AdminLoginSession
		if err := tx.First(&session, "id=? AND admin_id=? AND revoked_at IS NULL AND expires_at>?", current, id, now).Error; err != nil {
			return err
		}
		if action == "enable" {
			if setup == "" || a.TOTPEnabledAt != nil {
				return ErrFactor
			}
			step, ok := otp.Verify(setup, code, now, -1)
			if !ok {
				return ErrFactor
			}
			a.TOTPCipher = s.Box.Seal([]byte(setup), fmt.Sprintf("admin.totp.v1:%d", id))
			a.TOTPEnabledAt = &now
			a.TOTPLastStep = step
		} else if err := s.adminFactorTx(tx, &a, code, now); err != nil {
			return err
		}
		if action == "disable" {
			a.TOTPCipher = nil
			a.TOTPEnabledAt = nil
			a.TOTPLastStep = -1
		} else if action != "enable" && action != "recovery" {
			return ErrFactor
		}
		if err := tx.Where("admin_id=?", id).Delete(&AdminRecoveryCode{}).Error; err != nil {
			return err
		}
		if action != "disable" {
			for range 10 {
				raw := secret.Token()[:24]
				codes = append(codes, raw[:6]+"-"+raw[6:12]+"-"+raw[12:18]+"-"+raw[18:])
				if err := tx.Create(&AdminRecoveryCode{AdminID: id, CodeHash: secret.Hash(fmt.Sprintf("admin-recovery:%d:%s", id, raw))}).Error; err != nil {
					return err
				}
			}
		}
		a.MFAVersion++
		if err := tx.Save(&a).Error; err != nil {
			return err
		}
		if err := tx.Model(&AdminLoginSession{}).Where("admin_id=? AND id!=? AND revoked_at IS NULL", id, current).Update("revoked_at", now).Error; err != nil {
			return err
		}
		return AuditTx(tx, id, "admin.mfa_"+action, "security", ip)
	})
	return codes, err
}
func (s *Store) ResetAdminMFA(ctx context.Context, name, reason string) error {
	if strings.TrimSpace(reason) == "" || !validText(reason, 300) {
		return commerceError("请提供重置管理员 MFA 的原因")
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		var a Admin
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&a, "name=?", name).Error; err != nil {
			return err
		}
		if err := tx.Model(&a).Updates(map[string]any{"totp_cipher": nil, "totp_enabled_at": nil, "totp_last_step": -1, "mfa_version": gorm.Expr("mfa_version+1"), "session_version": gorm.Expr("session_version+1")}).Error; err != nil {
			return err
		}
		if err := tx.Where("admin_id=?", a.ID).Delete(&AdminRecoveryCode{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&AdminLoginSession{}).Where("admin_id=? AND revoked_at IS NULL", a.ID).Update("revoked_at", time.Now().UTC()).Error; err != nil {
			return err
		}
		return AuditTx(tx, a.ID, "admin.mfa_reset_cli", clipText(reason, 80), "cli")
	})
}
