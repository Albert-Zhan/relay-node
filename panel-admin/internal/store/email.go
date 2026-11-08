package store

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type EmailChallenge struct {
	CaptchaPolicyVersion int64
	ID                   string `gorm:"primaryKey"`
	Purpose, Email       string
	UserID               uint64
	SessionVersion       int64
	CodeHash             string
	Attempts             int
	ExpiresAt            time.Time
	ConsumedAt           *time.Time
	CreatedAt            time.Time
}
type EmailProof struct{ ID, Hash string }

var ErrEmailCode = errors.New("验证码无效、已使用或已过期，请重新获取")

// Attempts are committed independently, including failed codes. The successful
// proof is consumed in the same transaction as the account mutation.
func (s *Store) CheckEmailProof(ctx context.Context, proof EmailProof) (EmailChallenge, error) {
	var row EmailChallenge
	db := s.DB.WithContext(ctx)
	r := db.Model(&EmailChallenge{}).Where("id = ? AND consumed_at IS NULL AND expires_at > ? AND attempts < 5", proof.ID, time.Now().UTC()).Update("attempts", gorm.Expr("attempts + 1"))
	if r.Error != nil {
		return row, r.Error
	}
	if r.RowsAffected != 1 {
		return row, ErrEmailCode
	}
	if err := db.First(&row, "id = ?", proof.ID).Error; err != nil {
		return row, err
	}
	if subtle.ConstantTimeCompare([]byte(row.CodeHash), []byte(proof.Hash)) != 1 {
		return row, ErrEmailCode
	}
	return row, nil
}
func consumeEmail(tx *gorm.DB, proof EmailProof, purpose, email string, id uint64, version int64) error {
	r := tx.Model(&EmailChallenge{}).Where("id = ? AND purpose = ? AND email = ? AND user_id = ? AND session_version = ? AND code_hash = ? AND consumed_at IS NULL AND expires_at > ? AND attempts <= 5", proof.ID, purpose, email, id, version, proof.Hash, time.Now().UTC()).Update("consumed_at", time.Now().UTC())
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrEmailCode
	}
	return nil
}
func (s *Store) ApplyEmailProof(ctx context.Context, challenge EmailChallenge, proof EmailProof, password, ip string) error {
	hash := ""
	var err error
	if challenge.Purpose == "reset" {
		hash, err = PortalPasswordHash(password)
		if err != nil {
			return err
		}
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, challenge.UserID, challenge.SessionVersion); err != nil {
			return ErrEmailCode
		}
		var account PortalAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", challenge.UserID).Error; err != nil {
			return err
		}
		if account.Disabled || account.SessionVersion != challenge.SessionVersion {
			return ErrEmailCode
		}
		if challenge.Purpose == "verify" && account.Email != challenge.Email {
			return ErrEmailCode
		}
		if challenge.Purpose == "reset" && account.Email != challenge.Email {
			return ErrEmailCode
		}
		if challenge.Purpose == "change" && (len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(password)) != nil) {
			return ErrPortalPassword
		}
		if challenge.Purpose != "verify" && challenge.Purpose != "change" && challenge.Purpose != "reset" {
			return ErrEmailCode
		}
		if err := consumeEmail(tx, proof, challenge.Purpose, challenge.Email, account.UserID, account.SessionVersion); err != nil {
			return err
		}
		now := time.Now().UTC()
		updates := map[string]any{"updated_at": now}
		if challenge.Purpose == "reset" {
			updates["password_hash"] = hash
			updates["session_version"] = gorm.Expr("session_version + 1")
		} else {
			updates["email_verified_at"] = now
		}
		if challenge.Purpose == "change" {
			updates["email"] = challenge.Email
			updates["session_version"] = gorm.Expr("session_version + 1")
		}
		if err := tx.Model(&account).Updates(updates).Error; err != nil {
			return err
		}
		return PortalAuditTx(tx, account.UserID, "account.email_"+challenge.Purpose, ip)
	})
}
