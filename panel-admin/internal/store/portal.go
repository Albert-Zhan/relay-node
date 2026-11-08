package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type PortalSiteSettings struct {
	ID                  uint64    `gorm:"primaryKey" json:"-"`
	Name                string    `json:"name"`
	Tagline             string    `json:"tagline"`
	Description         string    `json:"description"`
	Announcement        string    `json:"announcement"`
	SupportURL          string    `json:"support_url"`
	RegistrationEnabled bool      `json:"registration_enabled"`
	UpdatedAt           time.Time `json:"updated_at"`
}
type PortalAccount struct {
	MFAVersion      int64      `gorm:"default:1" json:"-"`
	TOTPCipher      []byte     `json:"-"`
	TOTPEnabledAt   *time.Time `json:"totp_enabled_at"`
	TOTPLastStep    int64      `gorm:"default:-1" json:"-"`
	UserID          uint64     `gorm:"primaryKey" json:"user_id"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	PasswordHash    string     `json:"-"`
	SessionVersion  int64      `json:"-"`
	Disabled        bool       `json:"disabled"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
type PortalAudit struct {
	ID        uint64    `json:"id"`
	UserID    uint64    `json:"user_id"`
	Action    string    `json:"action"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"created_at"`
}

var ErrRegistrationClosed = errors.New("registration closed")
var ErrPortalPassword = errors.New("incorrect portal password")

func NormalizeEmail(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if len(value) > 254 || strings.ContainsFunc(value, func(r rune) bool { return r > 127 || unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return "", errors.New("请输入有效的登录邮箱")
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || address.Name != "" || !strings.Contains(value, "@") {
		return "", errors.New("请输入有效的登录邮箱")
	}
	return value, nil
}
func PortalPasswordHash(password string) (string, error) {
	if len(password) < 12 || len(password) > 72 {
		return "", errors.New("登录密码长度必须为 12–72 字节")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}
func PortalAuditTx(tx *gorm.DB, userID uint64, action, ip string) error {
	return tx.Create(&PortalAudit{UserID: userID, Action: action, IP: ip, CreatedAt: time.Now().UTC()}).Error
}
func (s *Store) PortalSite(ctx context.Context) (PortalSiteSettings, error) {
	var site PortalSiteSettings
	err := s.DB.WithContext(ctx).First(&site, 1).Error
	return site, err
}
func (s *Store) SavePortalSite(ctx context.Context, site PortalSiteSettings, actor uint64, ip string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old PortalSiteSettings
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, 1).Error; err != nil {
			return err
		}
		site.ID, site.UpdatedAt = 1, time.Now().UTC()
		if err := tx.Save(&site).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "portal.site_update", "site", ip)
	})
}

// Registration creates an unassigned, inactive proxy user. Logging in does not
// grant network access; a paid plan or an administrative grant enables service.
func (s *Store) RegisterPortal(ctx context.Context, name, email, password, ip string, proofs ...EmailProof) (PortalAccount, error) {
	return s.RegisterPortalWithPolicy(ctx, name, email, password, ip, RegistrationEvidence{}, proofs...)
}
func (s *Store) RegisterPortalWithPolicy(ctx context.Context, name, email, password, ip string, evidence RegistrationEvidence, proofs ...EmailProof) (PortalAccount, error) {
	var account PortalAccount
	hash, err := PortalPasswordHash(password)
	if err != nil {
		return account, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var site PortalSiteSettings
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&site, 1).Error; err != nil {
			return err
		}
		if !site.RegistrationEnabled {
			return ErrRegistrationClosed
		}
		policy, err := RegistrationPolicyTx(tx, true)
		if err != nil {
			return err
		}
		if !policy.Allows(email) {
			return commerceError("此邮箱域名暂不接受注册")
		}
		if policy.CaptchaEnabled && (!evidence.CaptchaVerified || evidence.PolicyVersion != policy.Version) {
			return ErrRegistrationPolicy
		}
		raw, err := json.Marshal(protocol.Credentials{UUID: secret.UUID(), Password: secret.Token()})
		if err != nil {
			return err
		}
		user := User{Name: name, Enabled: false, CredentialsCipher: s.Box.Seal(raw, "user.credentials.v1")}
		if err := tx.Create(&user).Error; err != nil {
			return err
		}
		account = PortalAccount{UserID: user.ID, Email: email, PasswordHash: hash, SessionVersion: 1}
		if len(proofs) > 0 {
			if err := consumeEmail(tx, proofs[0], "register", email, 0, 0); err != nil {
				return err
			}
			now := time.Now().UTC()
			account.EmailVerifiedAt = &now
		}
		if err := tx.Create(&account).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, user.ID, "account.register", ip)
	})
	return account, err
}

// All account mutations take the user lock first, matching subscription and
// administrative user changes. Password changes revoke every previous session.
func (s *Store) SavePortalAccount(ctx context.Context, id uint64, email, password string, disabled bool, actor uint64, ip string) error {
	hash := ""
	if password != "" {
		var err error
		hash, err = PortalPasswordHash(password)
		if err != nil {
			return err
		}
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
			return err
		}
		var account PortalAccount
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if hash == "" {
				return ErrPortalPassword
			}
			account = PortalAccount{UserID: id, Email: email, PasswordHash: hash, SessionVersion: 1, Disabled: disabled}
			if err := tx.Create(&account).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			values := map[string]any{"email": email, "disabled": disabled, "session_version": gorm.Expr("session_version + 1"), "updated_at": time.Now().UTC()}
			if account.Email != email {
				values["email_verified_at"] = nil
			}
			if hash != "" {
				values["password_hash"] = hash
			}
			if err := tx.Model(&account).Updates(values).Error; err != nil {
				return err
			}
		}
		return AuditTx(tx, actor, "user.portal_account", fmt.Sprint(id), ip)
	})
}
func (s *Store) ChangePortalPassword(ctx context.Context, id uint64, version int64, current, password, ip string) error {
	hash, err := PortalPasswordHash(password)
	if err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
			return err
		}
		var account PortalAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", id).Error; err != nil {
			return err
		}
		if account.Disabled || account.SessionVersion != version || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(current)) != nil {
			return ErrPortalPassword
		}
		if err := tx.Model(&account).Updates(map[string]any{"password_hash": hash, "session_version": gorm.Expr("session_version + 1"), "updated_at": time.Now().UTC()}).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, id, "account.password", ip)
	})
}
