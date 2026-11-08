package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserSubscription struct {
	UserID      uint64    `gorm:"primaryKey" json:"-"`
	TokenHash   string    `json:"-"`
	TokenCipher []byte    `json:"-"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func subscriptionPurpose(id uint64) string { return fmt.Sprintf("user.subscription.v1:%d", id) }
func (s *Store) SubscriptionToken(sub UserSubscription) (string, error) {
	data, err := s.Box.Open(sub.TokenCipher, subscriptionPurpose(sub.UserID))
	if err != nil {
		return "", err
	}
	if secret.Hash(string(data)) != sub.TokenHash {
		return "", errors.New("invalid subscription token")
	}
	return string(data), nil
}

// User locking serializes create, rotation and status changes even before a
// subscription row exists. Mutations and their secret-free audit commit together.
func (s *Store) ChangeSubscription(ctx context.Context, id, actor uint64, ip, action string, enabled bool) error {
	return s.changeSubscription(ctx, id, actor, ip, action, enabled, 0)
}
func (s *Store) ChangeOwnSubscription(ctx context.Context, id uint64, version int64, ip, action string, enabled bool) error {
	if version < 1 {
		return ErrPortalPassword
	}
	return s.changeSubscription(ctx, id, id, ip, action, enabled, version)
}
func (s *Store) changeSubscription(ctx context.Context, id, actor uint64, ip, action string, enabled bool, portalVersion int64) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
			return err
		}
		if portalVersion > 0 {
			var account PortalAccount
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", id).Error; err != nil {
				return err
			}
			if account.Disabled || account.SessionVersion != portalVersion {
				return ErrPortalPassword
			}
		}
		var sub UserSubscription
		err := tx.First(&sub, "user_id = ?", id).Error
		missing := errors.Is(err, gorm.ErrRecordNotFound)
		if err != nil && !missing {
			return err
		}
		if action == "create" && !missing {
			return nil
		}
		if action != "create" && missing {
			return gorm.ErrRecordNotFound
		}
		if action == "create" || action == "rotate" {
			if action == "rotate" {
				credentials, err := json.Marshal(protocol.Credentials{UUID: secret.UUID(), Password: secret.Token()})
				if err != nil {
					return err
				}
				// Revoke downloaded configurations and the URL as one mutation.
				if err := tx.Model(&User{}).Where("id = ?", id).Update("credentials_cipher", s.Box.Seal(credentials, "user.credentials.v1")).Error; err != nil {
					return err
				}
			}
			token := secret.Token()
			sub.TokenHash, sub.TokenCipher = secret.Hash(token), s.Box.Seal([]byte(token), subscriptionPurpose(id))
			if missing {
				sub.UserID, sub.CreatedAt, sub.Enabled = id, time.Now().UTC(), true
			}
		} else if action == "status" {
			sub.Enabled = enabled
		} else {
			return errors.New("invalid subscription action")
		}
		sub.UpdatedAt = time.Now().UTC()
		if err := tx.Save(&sub).Error; err != nil {
			return err
		}
		auditAction := "user.subscription_" + action
		if action == "rotate" {
			auditAction = "user.subscription_reset"
		}
		if portalVersion > 0 {
			return PortalAuditTx(tx, id, auditAction, ip)
		}
		return AuditTx(tx, actor, auditAction, fmt.Sprint(id), ip)
	})
}

type subscriptionPrincipal struct {
	User
	SubscriptionEnabled bool `gorm:"column:subscription_enabled"`
}

// SubscriptionUser reads the token grant and connection credentials from one
// InnoDB statement snapshot. An in-flight old-token request may get old
// credentials, but must never observe credentials issued by a concurrent reset.
func (s *Store) SubscriptionUser(ctx context.Context, hash string) (User, bool, error) {
	var row subscriptionPrincipal
	err := s.DB.WithContext(ctx).Table("user_subscriptions").
		Select("users.*, user_subscriptions.enabled AS subscription_enabled").
		Joins("JOIN users ON users.id = user_subscriptions.user_id").
		Where("user_subscriptions.token_hash = ?", hash).Take(&row).Error
	return row.User, row.SubscriptionEnabled, err
}
