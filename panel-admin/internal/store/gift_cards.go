package store

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type GiftCardBatch struct {
	ID           uint64     `json:"id"`
	RequestID    string     `json:"request_id"`
	RequestHash  string     `json:"-"`
	Amount       int64      `json:"amount"`
	Count        int        `json:"count"`
	ExpiresAt    *time.Time `json:"expires_at"`
	Note         string     `json:"note"`
	CreatedBy    uint64     `json:"created_by"`
	DisabledAt   *time.Time `json:"disabled_at"`
	DisabledNote string     `json:"disabled_note"`
	CreatedAt    time.Time  `json:"created_at"`
}

type GiftCard struct {
	ID           uint64     `json:"id"`
	BatchID      uint64     `json:"batch_id"`
	CodeHash     string     `json:"-"`
	CodeHint     string     `json:"code_hint"`
	Amount       int64      `json:"amount"`
	Status       string     `json:"status"`
	ExpiresAt    *time.Time `json:"expires_at"`
	RedeemedBy   uint64     `json:"redeemed_by"`
	RedeemedAt   *time.Time `json:"redeemed_at"`
	DisabledBy   uint64     `json:"disabled_by"`
	DisabledAt   *time.Time `json:"disabled_at"`
	DisabledNote string     `json:"disabled_note"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type GiftCardInput struct {
	RequestID string     `json:"request_id"`
	Amount    int64      `json:"amount"`
	Count     int        `json:"count"`
	ExpiresAt *time.Time `json:"expires_at"`
	Note      string     `json:"note"`
}

type GeneratedGiftCards struct {
	Batch  GiftCardBatch `json:"batch"`
	Codes  []string      `json:"codes"`
	Replay bool          `json:"replay"`
}

// Complete codes are returned only by generation and are never persisted.
func newGiftCode() (string, string, string, error) {
	var data [20]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", "", "", err
	}
	raw := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(data[:])
	parts := []string{"RC"}
	for i := 0; i < len(raw); i += 4 {
		parts = append(parts, raw[i:i+4])
	}
	return strings.Join(parts, "-"), secret.Hash("gift-card:v1:RC" + raw), "RC-" + raw[:4] + "-…-" + raw[28:], nil
}

func giftCodeHash(code string) (string, bool) {
	if len(code) > 128 {
		return "", false
	}
	code = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\r", "", "\n", "", "\t", "").Replace(code))
	if len(code) != 34 || !strings.HasPrefix(code, "RC") {
		return "", false
	}
	for _, c := range code[2:] {
		if (c < 'A' || c > 'Z') && (c < '2' || c > '7') {
			return "", false
		}
	}
	return secret.Hash("gift-card:v1:" + code), true
}

func (s *Store) GenerateGiftCards(ctx context.Context, in GiftCardInput, actor uint64, ip string, now time.Time) (GeneratedGiftCards, error) {
	out := GeneratedGiftCards{Codes: []string{}}
	in.Note = strings.TrimSpace(in.Note)
	if actor == 0 || !commerceKey.MatchString(in.RequestID) || in.Count < 1 || in.Count > 1000 || in.Amount < 1 || in.Amount > MaxMoney/int64(in.Count) || !validText(in.Note, 500) {
		return out, commerceError("请输入有效面额、1–1000 张数量、批次说明及请求编号，批次总面额不能超过金额上限")
	}
	if in.ExpiresAt != nil {
		expiry := in.ExpiresAt.UTC().Truncate(time.Microsecond)
		in.ExpiresAt = &expiry
	}
	raw, _ := json.Marshal(in)
	hash := secret.Hash(string(raw))
	codes := make([]string, in.Count)
	rows := make([]GiftCard, in.Count)
	for i := range rows {
		code, digest, hint, err := newGiftCode()
		if err != nil {
			return out, err
		}
		codes[i] = code
		rows[i] = GiftCard{CodeHash: digest, CodeHint: hint, Amount: in.Amount, Status: "active", ExpiresAt: in.ExpiresAt, CreatedAt: now, UpdatedAt: now}
	}
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		out = GeneratedGiftCards{Codes: []string{}}
		batch := GiftCardBatch{RequestID: in.RequestID, RequestHash: hash, Amount: in.Amount, Count: in.Count, ExpiresAt: in.ExpiresAt, Note: in.Note, CreatedBy: actor, CreatedAt: now}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&batch)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&batch, "request_id = ?", in.RequestID).Error; err != nil {
				return err
			}
			if batch.RequestHash != hash || batch.CreatedBy != actor {
				return commerceError("请求编号已用于另一批充值码")
			}
			out.Batch, out.Replay = batch, true
			return nil
		}
		if in.ExpiresAt != nil && (!in.ExpiresAt.After(now) || in.ExpiresAt.After(now.AddDate(10, 0, 0))) {
			return commerceError("有效期须晚于当前时间且不超过十年")
		}
		for i := range rows {
			rows[i].ID, rows[i].BatchID = 0, batch.ID
		}
		if err := tx.CreateInBatches(&rows, 100).Error; err != nil {
			return err
		}
		if err := AuditTx(tx, actor, "commerce.gift_generate", fmt.Sprint(batch.ID), ip); err != nil {
			return err
		}
		out.Batch, out.Codes = batch, codes
		return nil
	})
	if err != nil {
		return GeneratedGiftCards{Codes: []string{}}, err
	}
	return out, nil
}

type GiftCardRedemption struct {
	ID              uint64     `json:"id"`
	CodeHint        string     `json:"code_hint"`
	Amount          int64      `json:"amount"`
	RedeemedAt      *time.Time `json:"redeemed_at"`
	Balance         int64      `json:"balance"`
	AlreadyRedeemed bool       `json:"already_redeemed"`
}

func (s *Store) RedeemGiftCard(ctx context.Context, user uint64, version int64, code, ip string, now time.Time) (GiftCardRedemption, error) {
	var out GiftCardRedemption
	hash, valid := giftCodeHash(code)
	invalid := commerceError("充值码无效、已过期、已停用或已被兑换")
	if !valid {
		return out, invalid
	}
	if version <= 0 {
		return out, ErrPortalPassword
	}
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, user, version); err != nil {
			return err
		}
		var card GiftCard
		if err := tx.Select("id", "batch_id").First(&card, "code_hash = ?", hash).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return invalid
			}
			return err
		}
		// Batch before card is also the order used by individual and bulk revocation.
		var batch GiftCardBatch
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&batch, card.BatchID).Error; err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&card, card.ID).Error; err != nil {
			return err
		}
		replayed := card.Status == "redeemed" && card.RedeemedBy == user
		if !replayed {
			if card.Status != "active" || batch.DisabledAt != nil || (card.ExpiresAt != nil && !card.ExpiresAt.After(now)) {
				return invalid
			}
			if err := walletChange(tx, user, card.Amount, fmt.Sprintf("gift:%d", card.ID), "充值码兑换 "+card.CodeHint, 0); err != nil {
				return err
			}
			card.Status, card.RedeemedBy, card.RedeemedAt = "redeemed", user, &now
			if err := tx.Save(&card).Error; err != nil {
				return err
			}
			if err := AuditTx(tx, 0, "commerce.gift_redeem", fmt.Sprintf("%d:user:%d", card.ID, user), ip); err != nil {
				return err
			}
		}
		var wallet Wallet
		if err := tx.First(&wallet, "user_id = ?", user).Error; err != nil {
			return err
		}
		out = GiftCardRedemption{ID: card.ID, CodeHint: card.CodeHint, Amount: card.Amount, RedeemedAt: card.RedeemedAt, Balance: wallet.Balance, AlreadyRedeemed: replayed}
		return nil
	})
	return out, err
}

func (s *Store) DisableGiftCards(ctx context.Context, id uint64, wholeBatch bool, actor uint64, note, ip string, now time.Time) error {
	note = strings.TrimSpace(note)
	if id == 0 || actor == 0 || note == "" || !validText(note, 500) {
		return commerceError("停用充值码需要填写有效说明")
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		batchID := id
		if !wholeBatch {
			var card GiftCard
			if err := tx.Select("batch_id").First(&card, id).Error; err != nil {
				return err
			}
			batchID = card.BatchID
		}
		strength := "SHARE"
		if wholeBatch {
			strength = "UPDATE"
		}
		var batch GiftCardBatch
		if err := tx.Clauses(clause.Locking{Strength: strength}).First(&batch, batchID).Error; err != nil {
			return err
		}
		query := tx.Model(&GiftCard{}).Where("batch_id = ? AND status = 'active'", batchID)
		action := "commerce.gift_disable_batch"
		if wholeBatch {
			if batch.DisabledAt != nil {
				return nil
			}
			if err := tx.Model(&batch).Updates(map[string]any{"disabled_at": now, "disabled_note": note}).Error; err != nil {
				return err
			}
		} else {
			var card GiftCard
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&card, id).Error; err != nil {
				return err
			}
			if card.Status == "disabled" {
				return nil
			}
			if card.Status != "active" {
				return commerceError("已经兑换的充值码不能停用或扣回余额")
			}
			query = query.Where("id = ?", id)
			action = "commerce.gift_disable"
		}
		if err := query.Updates(map[string]any{"status": "disabled", "disabled_at": now, "disabled_by": actor, "disabled_note": note}).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, action, fmt.Sprint(id), ip)
	})
}
