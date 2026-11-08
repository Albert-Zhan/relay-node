package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AddTerm clamps a calendar month to its final valid day. January 31 plus one
// month is February's last day; repeated reset dates use the original anchor.
func AddTerm(anchor time.Time, months, days int) time.Time {
	anchor = anchor.UTC()
	if months == 0 {
		return anchor.AddDate(0, 0, days)
	}
	first := time.Date(anchor.Year(), anchor.Month()+time.Month(months), 1, anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), time.UTC)
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	day := anchor.Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), time.UTC).AddDate(0, 0, days)
}
func cycleAt(service UserService, index int64) time.Time {
	if service.ResetUnit == "month" {
		return AddTerm(service.StartedAt, int(index)*service.ResetEvery, 0)
	}
	return AddTerm(service.StartedAt, 0, int(index)*service.ResetEvery)
}
func cycleIndex(service UserService, now time.Time) int64 {
	var index int64
	if service.ResetUnit == "month" {
		index = int64((now.Year()-service.StartedAt.Year())*12+int(now.Month())-int(service.StartedAt.Month())) / int64(service.ResetEvery)
	} else {
		index = int64(now.Sub(service.StartedAt)/(24*time.Hour)) / int64(service.ResetEvery)
	}
	if index < 1 {
		index = 1
	}
	for cycleAt(service, index).After(now) && index > 1 {
		index--
	}
	for !cycleAt(service, index+1).After(now) {
		index++
	}
	return index
}
func archiveCycle(tx *gorm.DB, u User, service UserService, index int64, boundary, now time.Time) error {
	return tx.Create(&ServiceCycle{UserID: u.ID, OrderID: service.OrderID, CycleIndex: index, Upload: u.Upload, Download: u.Download, ResetAt: boundary, CreatedAt: now}).Error
}

// RunCommerce advances due users under their row locks. Replicas, overlapping
// runs and restarts cannot activate the same order or reset a cycle twice.
func (s *Store) RunCommerce(ctx context.Context, now time.Time) (int, error) {
	now = now.UTC()
	if err := s.DB.WithContext(ctx).Model(&CommerceOrder{}).Where("status = ? AND created_at <= ?", "pending", now.Add(-24*time.Hour)).Limit(1000).Updates(map[string]any{"status": "cancelled", "updated_at": now}).Error; err != nil {
		return 0, err
	}
	var ids []uint64
	err := s.DB.WithContext(ctx).Raw(`SELECT u.id FROM users u
 LEFT JOIN user_services s ON s.user_id = u.id
 LEFT JOIN commerce_orders active_order ON active_order.id = s.order_id
 WHERE u.deleted_at IS NULL AND (
  s.next_reset_at <= ? OR
  (u.expires_at <= ? AND active_order.status = 'active') OR
  (u.enabled = TRUE AND u.expires_at IS NOT NULL AND u.expires_at <= ? AND EXISTS
   (SELECT 1 FROM commerce_orders q WHERE q.user_id = u.id AND q.status = 'queued')))
 ORDER BY u.id LIMIT 100`, now, now, now).Scan(&ids).Error
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err = s.advanceCommerceUser(ctx, id, now); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
func (s *Store) advanceCommerceUser(ctx context.Context, id uint64, now time.Time) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		user, err := commerceUser(tx, id, 0)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		for step := 0; step < 20; step++ {
			var service UserService
			err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&service, "user_id = ?", id).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			expired := user.ExpiresAt != nil && !user.ExpiresAt.After(now)
			if expired {
				if service.UserID > 0 {
					var order CommerceOrder
					if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, service.OrderID).Error; err != nil {
						return err
					}
					if order.Status == "active" {
						if err = archiveCycle(tx, user, service, service.ResetIndex+1, *user.ExpiresAt, now); err != nil {
							return err
						}
						if err = tx.Model(&order).Updates(map[string]any{"status": "expired", "updated_at": now}).Error; err != nil {
							return err
						}
					}
					if service.NextResetAt != nil {
						if err = tx.Model(&service).Update("next_reset_at", nil).Error; err != nil {
							return err
						}
					}
				}
				if !user.Enabled {
					return nil
				}
				var next CommerceOrder
				err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ? AND status = ?", id, "queued").Order("id ASC").First(&next).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				if err != nil {
					return err
				}
				var snapshot OrderSnapshot
				if err = json.Unmarshal([]byte(next.Snapshot), &snapshot); err != nil {
					return err
				}
				start := *user.ExpiresAt
				if next.PaidAt != nil && next.PaidAt.After(start) {
					start = *next.PaidAt
				}
				if err = activatePlan(tx, &user, &next, snapshot, start); err != nil {
					return err
				}
				if err = tx.Save(&next).Error; err != nil {
					return err
				}
				if err = PortalAuditTx(tx, id, "service.activate", "system"); err != nil {
					return err
				}
				continue
			}
			if service.UserID == 0 || service.NextResetAt == nil || service.NextResetAt.After(now) {
				return nil
			}
			index := cycleIndex(service, now)
			boundary := cycleAt(service, index)
			if user.ExpiresAt != nil && !boundary.Before(*user.ExpiresAt) {
				return nil
			}
			if err = archiveCycle(tx, user, service, index, boundary, now); err != nil {
				return err
			}
			if err = tx.Model(&User{}).Where("id = ?", id).Updates(map[string]any{"notification_traffic_epoch": gorm.Expr("notification_traffic_epoch + 1"), "quota": service.BaseQuota, "upload": 0, "download": 0, "updated_at": now}).Error; err != nil {
				return err
			}
			next := cycleAt(service, index+1)
			if err = tx.Model(&service).Updates(map[string]any{"reset_index": index, "next_reset_at": next, "last_reset_at": boundary, "updated_at": now}).Error; err != nil {
				return err
			}
			return PortalAuditTx(tx, id, "service.traffic_reset", "system")
		}
		return nil
	})
}
