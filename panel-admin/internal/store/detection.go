package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrDetectionConflict = errors.New("audit event content conflict")
var ErrDetectionInvalid = errors.New("invalid audit event")

type DetectionEvent struct {
	RuleID      uint64 `json:"list_id"`
	UserID      uint64 `json:"user_id"`
	EventID     string `json:"event_id"`
	Destination string `json:"destination"`
	Action      string `json:"action"`
	Count       int64  `json:"count"`
	FirstSeen   int64  `json:"first_seen"`
	LastSeen    int64  `json:"last_seen"`
	Legacy      bool   `json:"-"`
}
type DetectionReceipt struct {
	NodeID      uint64 `gorm:"primaryKey"`
	EventID     string `gorm:"primaryKey"`
	PayloadHash string
	CreatedAt   time.Time
}

func detectionHash(e DetectionEvent) string {
	// Freeze the v1 receipt digest independently of future request/display fields.
	canonical := struct {
		RuleID      uint64 `json:"list_id"`
		UserID      uint64 `json:"user_id"`
		EventID     string `json:"event_id"`
		Destination string `json:"destination"`
		Action      string `json:"action"`
		Count       int64  `json:"count"`
		FirstSeen   int64  `json:"first_seen"`
		LastSeen    int64  `json:"last_seen"`
	}{e.RuleID, e.UserID, e.EventID, e.Destination, e.Action, e.Count, e.FirstSeen, e.LastSeen}
	raw, _ := json.Marshal(canonical, json.Deterministic(true))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func eventFromLog(r DetectionLog) DetectionEvent {
	return DetectionEvent{RuleID: r.RuleID, UserID: r.UserID, EventID: r.EventID, Destination: r.Destination, Action: r.Action, Count: r.Count, FirstSeen: r.FirstSeen.Unix(), LastSeen: r.LastSeen.Unix()}
}
func validEventID(v string) bool {
	if len(v) != 36 || v[8] != '-' || v[13] != '-' || v[18] != '-' || v[23] != '-' || strings.ToLower(v) != v || v == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(v, "-", ""))
	return err == nil && len(raw) == 16
}
func validAuditDestination(v string) bool {
	if len(v) == 0 || len(v) > 512 || !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
		return false
	}
	network, address, ok := strings.Cut(v, ":")
	if !ok || (network != "tcp" && network != "udp") {
		return false
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}

// ApplyDetection performs a bounded number of lookups, independent of row count.
// Receipts outlive log retention so delayed retries cannot resurrect cleaned logs.
func (s *Store) ApplyDetection(ctx context.Context, nodeID uint64, events []DetectionEvent, now time.Time) error {
	if len(events) > 200 {
		return ErrDetectionInvalid
	}
	unique := []DetectionEvent{}
	hashes := map[string]string{}
	ids := []string{}
	for _, e := range events {
		if !validEventID(e.EventID) || e.RuleID == 0 || e.UserID == 0 || e.Count <= 0 || e.Count > 1_000_000_000 || e.FirstSeen <= 0 || e.LastSeen < e.FirstSeen || e.LastSeen > now.Unix()+300 || (e.Action != "block" && e.Action != "log") || (!e.Legacy && !validAuditDestination(e.Destination)) {
			return ErrDetectionInvalid
		}
		h := detectionHash(e)
		if old, ok := hashes[e.EventID]; ok {
			if old != h {
				return ErrDetectionConflict
			}
			continue
		}
		unique = append(unique, e)
		hashes[e.EventID] = h
		ids = append(ids, e.EventID)
	}
	if len(unique) == 0 {
		return nil
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var node Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&node, nodeID).Error; err != nil {
			return err
		}
		var receipts []DetectionReceipt
		if err := tx.Where("node_id = ? AND event_id IN ?", nodeID, ids).Find(&receipts).Error; err != nil {
			return err
		}
		known := map[string]bool{}
		for _, r := range receipts {
			if r.PayloadHash != hashes[r.EventID] {
				return ErrDetectionConflict
			}
			known[r.EventID] = true
		}
		unknownIDs := []string{}
		for _, e := range unique {
			if !known[e.EventID] {
				unknownIDs = append(unknownIDs, e.EventID)
			}
		}
		if len(unknownIDs) == 0 {
			return nil
		}
		// Seed receipts for logs written before this migration, without re-inserting.
		var oldLogs []DetectionLog
		if err := tx.Where("node_id = ? AND event_id IN ?", nodeID, unknownIDs).Find(&oldLogs).Error; err != nil {
			return err
		}
		receiptRows := []DetectionReceipt{}
		for _, r := range oldLogs {
			h := detectionHash(eventFromLog(r))
			if h != hashes[r.EventID] {
				return ErrDetectionConflict
			}
			known[r.EventID] = true
			receiptRows = append(receiptRows, DetectionReceipt{NodeID: nodeID, EventID: r.EventID, PayloadHash: h, CreatedAt: now})
		}
		ruleIDs, userIDs := []uint64{}, []uint64{}
		for _, e := range unique {
			if !known[e.EventID] {
				ruleIDs = append(ruleIDs, e.RuleID)
				userIDs = append(userIDs, e.UserID)
			}
		}
		rules := []DetectionRule{}
		bindings := []NodeUser{}
		if len(ruleIDs) > 0 {
			if err := tx.Where("id IN ?", ruleIDs).Find(&rules).Error; err != nil {
				return err
			}
			if err := tx.Where("node_id = ? AND user_id IN ?", nodeID, userIDs).Find(&bindings).Error; err != nil {
				return err
			}
		}
		names := map[uint64]string{}
		users := map[uint64]bool{}
		for _, r := range rules {
			names[r.ID] = r.Name
		}
		for _, b := range bindings {
			users[b.UserID] = true
		}
		logs := []DetectionLog{}
		for _, e := range unique {
			if known[e.EventID] {
				continue
			}
			name, ok := names[e.RuleID]
			if !ok || !users[e.UserID] {
				return ErrDetectionInvalid
			}
			logs = append(logs, DetectionLog{NodeID: nodeID, UserID: e.UserID, RuleID: e.RuleID, EventID: e.EventID, RuleName: name, Destination: e.Destination, Action: e.Action, Count: e.Count, FirstSeen: time.Unix(e.FirstSeen, 0).UTC(), LastSeen: time.Unix(e.LastSeen, 0).UTC(), CreatedAt: now})
			receiptRows = append(receiptRows, DetectionReceipt{NodeID: nodeID, EventID: e.EventID, PayloadHash: hashes[e.EventID], CreatedAt: now})
		}
		if len(receiptRows) > 0 {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&receiptRows, 500).Error; err != nil {
				return err
			}
		}
		if len(logs) > 0 {
			return tx.CreateInBatches(&logs, 200).Error
		}
		return nil
	})
}

// DeleteDetectionBefore preserves retry identities before removing old display rows.
func DeleteDetectionBefore(tx *gorm.DB, cutoff time.Time, limit int) (int64, error) {
	if limit < 1 || limit > 5000 {
		return 0, ErrDetectionInvalid
	}
	rows := []DetectionLog{}
	if err := tx.Where("created_at < ?", cutoff).Order("created_at ASC,id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	receipts := make([]DetectionReceipt, 0, len(rows))
	ids := make([]uint64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		receipts = append(receipts, DetectionReceipt{NodeID: r.NodeID, EventID: r.EventID, PayloadHash: detectionHash(eventFromLog(r)), CreatedAt: r.CreatedAt})
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&receipts, 500).Error; err != nil {
		return 0, err
	}
	result := tx.Where("id IN ?", ids).Delete(&DetectionLog{})
	return result.RowsAffected, result.Error
}
