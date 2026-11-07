package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DetectionRetention struct {
	ID              int        `gorm:"primaryKey" json:"-"`
	Enabled         bool       `json:"enabled"`
	KeepDays        int        `json:"keep_days"`
	BatchSize       int        `json:"batch_size"`
	IntervalMinutes int        `json:"interval_minutes"`
	NextRunAt       time.Time  `json:"next_run_at"`
	LastRunAt       *time.Time `json:"last_run_at"`
	LastDeleted     int64      `json:"last_deleted"`
	TotalDeleted    int64      `json:"total_deleted"`
	LastError       string     `json:"last_error"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
type NodeAuditRuntime struct {
	NodeID          uint64     `gorm:"primaryKey" json:"node_id"`
	ObservedAt      int64      `json:"observed_at"`
	LastSeenAt      time.Time  `json:"last_seen_at"`
	PendingEvents   int64      `json:"pending_events"`
	PendingHits     int64      `json:"pending_hits"`
	StorageBytes    int64      `json:"storage_bytes"`
	BufferedEvents  int64      `json:"buffered_events"`
	BufferedHits    int64      `json:"buffered_hits"`
	DroppedTotal    int64      `json:"dropped_total"`
	OldestPendingAt *time.Time `json:"oldest_pending_at"`
	LastSuccessAt   *time.Time `json:"last_success_at"`
	LastError       string     `json:"last_error"`
	StorageError    string     `json:"storage_error"`
}

func (s *Store) RunDetectionRetention(ctx context.Context, now time.Time) (bool, error) {
	ran := false
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p DetectionRetention
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, 1).Error; err != nil {
			return err
		}
		if !p.Enabled || p.NextRunAt.After(now) {
			return nil
		}
		if p.KeepDays < 1 || p.KeepDays > 3650 || p.BatchSize < 100 || p.BatchSize > 5000 || p.IntervalMinutes < 1 || p.IntervalMinutes > 1440 {
			return errors.New("invalid retention policy")
		}
		n, err := DeleteDetectionBefore(tx, now.AddDate(0, 0, -p.KeepDays), p.BatchSize)
		if err != nil {
			return err
		}
		next := now.Add(time.Duration(p.IntervalMinutes) * time.Minute)
		if n == int64(p.BatchSize) {
			next = now.Add(time.Minute)
		}
		ran = true
		return tx.Model(&p).Updates(map[string]any{"last_run_at": now, "next_run_at": next, "last_deleted": n, "total_deleted": gorm.Expr("total_deleted + ?", n), "last_error": ""}).Error
	})
	if err != nil && !errors.Is(ctx.Err(), context.Canceled) {
		stateCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		s.DB.WithContext(stateCtx).Model(&DetectionRetention{}).Where("id = 1").Updates(map[string]any{"last_error": "cleanup_failed"})
	}
	return ran, err
}
