package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrBatchConflict = errors.New("traffic batch ID reused with different content")

func billBytes(raw, rate, carry int64) (int64, int64, error) {
	if raw < 0 || raw > 1<<40 || rate < 1 || rate > 100000 || carry < -500 || carry > 499 {
		return 0, 0, errors.New("invalid billing input")
	}
	weighted := raw*rate + carry
	billed := (weighted + 500) / 1000
	return billed, weighted - billed*1000, nil
}

// ApplyTrafficBatch records the receipt and all accounting in one transaction.
// Receipts are retained: removing them would allow a delayed retry to be billed twice.
func (s *Store) ApplyTrafficBatch(ctx context.Context, nodeID uint64, batchID string, rows []Traffic) error {
	return s.ApplyTrafficBatchAt(ctx, nodeID, batchID, rows, nil)
}
func trafficPolicyTx(tx *gorm.DB, nodeID uint64, at time.Time) (NodeBillingPolicy, int64, error) {
	var n Node
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, nodeID).Error; err != nil {
		return NodeBillingPolicy{}, 0, err
	}
	p, err := billingPolicyAtTx(tx, n, at)
	if err != nil {
		return p, 0, err
	}
	rate, err := p.RateAt(at)
	return p, rate, err
}
func (s *Store) ApplyTrafficBatchAt(ctx context.Context, nodeID uint64, batchID string, rows []Traffic, collectedAt *time.Time) error {
	now := time.Now().UTC()
	at := now
	if collectedAt != nil {
		t := collectedAt.UTC().Truncate(time.Second)
		if t.Before(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)) || t.After(now.Add(5*time.Minute)) {
			return errors.New("invalid traffic collection time")
		}
		collectedAt = &t
		at = t
	}
	raw, err := json.Marshal(rows, json.Deterministic(true))
	if err != nil {
		return err
	}
	if collectedAt != nil {
		raw, err = json.Marshal(struct {
			Rows        []Traffic `json:"rows"`
			CollectedAt int64     `json:"collected_at"`
		}{rows, collectedAt.Unix()}, json.Deterministic(true))
		if err != nil {
			return err
		}
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var node Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&node, nodeID).Error; err != nil {
			return err
		}
		var receipt TrafficReceipt
		err := tx.First(&receipt, "node_id = ? AND batch_id = ?", nodeID, batchID).Error
		if err == nil {
			if receipt.PayloadHash != digest {
				return ErrBatchConflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		policy, rate, err := trafficPolicyTx(tx, nodeID, at)
		if err != nil {
			return err
		}
		if err := applyTrafficTx(tx, nodeID, rows, at, rate); err != nil {
			return err
		}
		return tx.Create(&TrafficReceipt{NodeID: nodeID, BatchID: batchID, PayloadHash: digest, CreatedAt: now, BillingPolicyID: policy.ID, RateMillis: rate, CollectedAt: collectedAt}).Error
	})
}
