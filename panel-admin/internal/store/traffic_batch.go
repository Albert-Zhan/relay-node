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
	raw, err := json.Marshal(rows, json.Deterministic(true))
	if err != nil {
		return err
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
		if err := applyTrafficTx(tx, nodeID, rows); err != nil {
			return err
		}
		return tx.Create(&TrafficReceipt{NodeID: nodeID, BatchID: batchID, PayloadHash: digest, CreatedAt: time.Now().UTC()}).Error
	})
}
