//go:build unix || (windows && windowsdev)

package trafficqueue

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

type AuditStats struct {
	Events, Hits, StorageBytes, Dropped int64
	Oldest, LastSuccess                 *time.Time
	LastError                           string
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
func (q *Queue) EnqueueAudit(identity string, rows []api.DetectResult) error {
	if identity == "" || len(rows) == 0 || len(rows) > 200 {
		return errors.New("invalid audit batch")
	}
	payloads := map[string][]byte{}
	unique := make([]api.DetectResult, 0, len(rows))
	ids := []any{identity}
	for _, r := range rows {
		if r.MatchReason != "" && r.MatchReason != "bittorrent_protocol" && r.MatchReason != "public_tracker" {
			return errors.New("invalid audit match reason")
		}
		if r.UID <= 0 || r.RuleID <= 0 || len(r.EventID) != 36 || len(r.Destination) == 0 || len(r.Destination) > 512 || r.Count <= 0 || r.Count > 1_000_000_000 || r.FirstSeen <= 0 || r.LastSeen < r.FirstSeen || (r.Action != "block" && r.Action != "log") {
			return errors.New("invalid audit event")
		}
		raw, err := json.Marshal(r)
		if err != nil {
			return err
		}
		if prev, ok := payloads[r.EventID]; ok {
			if !bytes.Equal(prev, raw) {
				return errors.New("audit event content conflict")
			}
			continue
		}
		payloads[r.EventID] = raw
		unique = append(unique, r)
		ids = append(ids, r.EventID)
	}
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	existing, err := tx.Query("SELECT event_id,payload FROM audit_events WHERE identity=? AND event_id IN ("+placeholders(len(unique))+")", ids...)
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for existing.Next() {
		var id string
		var raw []byte
		if err = existing.Scan(&id, &raw); err != nil {
			existing.Close()
			return err
		}
		if !bytes.Equal(raw, payloads[id]) {
			existing.Close()
			return errors.New("audit event content conflict")
		}
		known[id] = true
	}
	err = existing.Err()
	existing.Close()
	if err != nil {
		return err
	}
	var count, used int64
	if err = tx.QueryRow("SELECT items,storage_bytes FROM queue_usage WHERE kind='audit' AND identity=''").Scan(&count, &used); err != nil {
		return err
	}
	var added int64
	newCount := 0
	for _, r := range unique {
		if !known[r.EventID] {
			added += int64(len(payloads[r.EventID]))
			newCount++
		}
	}
	if count+int64(newCount) > 100000 || used+added > q.auditLimit {
		return ErrFull
	}
	for _, r := range unique {
		if known[r.EventID] {
			continue
		}
		if _, err = tx.Exec("INSERT INTO audit_events(identity,event_id,payload,bytes,hits,created_at) VALUES(?,?,?,?,?,?)", identity, r.EventID, payloads[r.EventID], len(payloads[r.EventID]), r.Count, time.Now().Unix()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (q *Queue) PeekAudit(identity string) ([]api.DetectResult, error) {
	rows, err := q.db.Query("SELECT payload FROM audit_events WHERE identity=? ORDER BY seq LIMIT 200", identity)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []api.DetectResult{}
	for rows.Next() {
		var raw []byte
		var r api.DetectResult
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &r); err != nil {
			return nil, errors.New("invalid persisted audit event")
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
func (q *Queue) AckAudit(identity string, events []api.DetectResult) error {
	if len(events) == 0 || len(events) > 200 {
		return errors.New("invalid audit acknowledgement")
	}
	args := []any{identity}
	for _, r := range events {
		args = append(args, r.EventID)
	}
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec("DELETE FROM audit_events WHERE identity=? AND event_id IN ("+placeholders(len(events))+")", args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n != int64(len(events)) {
		return errors.New("audit acknowledgement not found")
	}
	if _, err = tx.Exec("INSERT INTO audit_metrics(identity,last_success,last_error) VALUES(?,?,'') ON CONFLICT(identity) DO UPDATE SET last_success=excluded.last_success,last_error=''", identity, time.Now().Unix()); err != nil {
		return err
	}
	return tx.Commit()
}
func (q *Queue) AddAuditDrops(identity string, n int64) error {
	if n <= 0 {
		return nil
	}
	_, err := q.db.Exec("INSERT INTO audit_metrics(identity,dropped) VALUES(?,?) ON CONFLICT(identity) DO UPDATE SET dropped=CASE WHEN dropped>9223372036854775807-excluded.dropped THEN 9223372036854775807 ELSE dropped+excluded.dropped END", identity, n)
	return err
}
func (q *Queue) SetAuditError(identity, code string) error {
	if code != "" && code != "audit_report_failed" {
		return fmt.Errorf("invalid audit error classification")
	}
	_, err := q.db.Exec("INSERT INTO audit_metrics(identity,last_error) VALUES(?,?) ON CONFLICT(identity) DO UPDATE SET last_error=excluded.last_error", identity, code)
	return err
}
func (q *Queue) AuditStats(identity string) (AuditStats, error) {
	var s AuditStats
	var oldest, last int64
	if err := q.db.QueryRow(`SELECT COALESCE(items,0),COALESCE(units,0),COALESCE(storage_bytes,0),
		COALESCE((SELECT MIN(created_at) FROM audit_events WHERE identity=?),0)
		FROM (SELECT 1) LEFT JOIN queue_usage ON kind='audit' AND identity=? AND identity<>''`, identity, identity).Scan(&s.Events, &s.Hits, &s.StorageBytes, &oldest); err != nil {
		return s, err
	}
	if err := q.db.QueryRow("SELECT COALESCE((SELECT dropped FROM audit_metrics WHERE identity=?),0),COALESCE((SELECT last_success FROM audit_metrics WHERE identity=?),0),COALESCE((SELECT last_error FROM audit_metrics WHERE identity=?),'')", identity, identity, identity).Scan(&s.Dropped, &last, &s.LastError); err != nil {
		return s, err
	}
	if oldest > 0 {
		t := time.Unix(oldest, 0).UTC()
		s.Oldest = &t
	}
	if last > 0 {
		t := time.Unix(last, 0).UTC()
		s.LastSuccess = &t
	}
	return s, nil
}
