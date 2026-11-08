package store

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type NodeTrafficCycle struct {
	ID         uint64     `json:"id"`
	NodeID     uint64     `json:"node_id"`
	StartedAt  *time.Time `json:"started_at"`
	BoundaryAt time.Time  `json:"boundary_at"`
	Upload     int64      `json:"upload"`
	Download   int64      `json:"download"`
	Reason     string     `json:"reason"`
	CreatedAt  time.Time  `json:"created_at"`
}

func NodeMonthBoundary(year int, month time.Month, day int) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return time.Date(year, month, min(day, last), 0, 0, 0, 0, time.UTC)
}
func NextNodeReset(now time.Time, day int) time.Time {
	now = now.UTC()
	at := NodeMonthBoundary(now.Year(), now.Month(), day)
	if !at.After(now) {
		at = NodeMonthBoundary(now.Year(), now.Month()+1, day)
	}
	return at
}
func resetNodeTx(tx *gorm.DB, n *Node, boundary, now time.Time, reason string) error {
	if err := tx.Create(&NodeTrafficCycle{NodeID: n.ID, StartedAt: n.TrafficCycleStartedAt, BoundaryAt: boundary, Upload: n.Upload, Download: n.Download, Reason: reason, CreatedAt: now}).Error; err != nil {
		return err
	}
	n.Upload, n.Download = 0, 0
	n.TrafficCycleStartedAt = &boundary
	n.LastTrafficResetAt = &boundary
	return tx.Model(n).Updates(map[string]any{"upload": 0, "download": 0, "traffic_cycle_started_at": boundary, "last_traffic_reset_at": boundary, "updated_at": now}).Error
}
func (s *Store) RunNodeTrafficCycles(ctx context.Context, now time.Time) error {
	now = now.UTC()
	var ids []uint64
	if err := s.DB.WithContext(ctx).Model(&Node{}).Where("deleted_at IS NULL AND traffic_reset_day>0 AND next_traffic_reset_at<=?", now).Order("next_traffic_reset_at,id").Limit(100).Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.commerceTx(ctx, func(tx *gorm.DB) error {
			var n Node
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, "id=? AND deleted_at IS NULL", id).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			if n.TrafficResetDay < 1 || n.NextTrafficResetAt == nil || n.NextTrafficResetAt.After(now) {
				return nil
			}
			boundary := NodeMonthBoundary(now.Year(), now.Month(), n.TrafficResetDay)
			if boundary.After(now) {
				boundary = NodeMonthBoundary(now.Year(), now.Month()-1, n.TrafficResetDay)
			}
			if err := resetNodeTx(tx, &n, boundary, now, "scheduled"); err != nil {
				return err
			}
			next := NextNodeReset(now, n.TrafficResetDay)
			if err := tx.Model(&n).Update("next_traffic_reset_at", next).Error; err != nil {
				return err
			}
			return AuditTx(tx, 0, "node.traffic_cycle", fmt.Sprint(id), "system")
		}); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) ResetNodeTraffic(ctx context.Context, id, actor uint64, ip string, now time.Time) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		var n Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, "id=? AND deleted_at IS NULL", id).Error; err != nil {
			return err
		}
		if err := resetNodeTx(tx, &n, now, now, "manual"); err != nil {
			return err
		}
		if n.TrafficResetDay > 0 && n.NextTrafficResetAt != nil && !n.NextTrafficResetAt.After(now) {
			next := NextNodeReset(now, n.TrafficResetDay)
			if err := tx.Model(&n).Update("next_traffic_reset_at", next).Error; err != nil {
				return err
			}
		}
		return AuditTx(tx, actor, "node.reset_traffic", fmt.Sprint(id), ip)
	})
}
