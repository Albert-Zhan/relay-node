package store

import (
	"context"
	"errors"
	"fmt"
	"time"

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
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
			return err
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
		return AuditTx(tx, actor, "user.subscription_"+action, fmt.Sprint(id), ip)
	})
}
