package store

import (
	"context"
	"time"

	"gorm.io/gorm"
)

// AccessState is effective admission, independent of the administrator's enabled switch.
type AccessState string

const (
	AccessAvailable      AccessState = "available"
	AccessDeleted        AccessState = "deleted"
	AccessDisabled       AccessState = "disabled"
	AccessExpired        AccessState = "expired"
	AccessQuotaExhausted AccessState = "quota_exhausted"
)

func quotaExhausted(limit, upload, download int64) bool {
	// Subtraction avoids overflow when counters are close to MaxInt64.
	return limit > 0 && (upload >= limit || download >= limit-upload)
}
func (u User) AccessState(now time.Time) AccessState {
	switch {
	case u.DeletedAt != nil:
		return AccessDeleted
	case !u.Enabled:
		return AccessDisabled
	case u.ExpiresAt != nil && !u.ExpiresAt.After(now):
		return AccessExpired
	case quotaExhausted(u.Quota, u.Upload, u.Download):
		return AccessQuotaExhausted
	default:
		return AccessAvailable
	}
}
func (n Node) AccessState() AccessState {
	switch {
	case n.DeletedAt != nil:
		return AccessDeleted
	case !n.Enabled:
		return AccessDisabled
	case quotaExhausted(n.TrafficLimit, n.Upload, n.Download):
		return AccessQuotaExhausted
	default:
		return AccessAvailable
	}
}

// Keep query predicates beside the in-memory policy. Integration tests verify
// their parity, including exact expiry and quota boundaries.
func eligibleUserScope(now time.Time) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("users.enabled = ? AND users.deleted_at IS NULL", true).
			Where("users.expires_at IS NULL OR users.expires_at > ?", now.UTC()).
			Where("users.quota = 0 OR (users.upload < users.quota AND users.download < users.quota - users.upload)")
	}
}
func eligibleNodeScope(db *gorm.DB) *gorm.DB {
	return db.Where("nodes.enabled = ? AND nodes.deleted_at IS NULL", true).
		Where("nodes.traffic_limit = 0 OR (nodes.upload < nodes.traffic_limit AND nodes.download < nodes.traffic_limit - nodes.upload)")
}

func (s *Store) EligibleNodes(ctx context.Context, user User, now time.Time) ([]Node, error) {
	nodes := make([]Node, 0)
	if user.AccessState(now) != AccessAvailable {
		return nodes, nil
	}
	err := s.DB.WithContext(ctx).Model(&Node{}).Select("nodes.*").
		Joins("JOIN node_users ON node_users.node_id = nodes.id").
		Where("node_users.user_id = ? AND node_users.enabled = ?", user.ID, true).
		Scopes(eligibleNodeScope).Order("nodes.id ASC").Find(&nodes).Error
	return nodes, err
}

// Eligibility scopes are shared by admission and administration summaries.
func EligibleUserScope(now time.Time) func(*gorm.DB) *gorm.DB { return eligibleUserScope(now) }
func EligibleNodeScope(db *gorm.DB) *gorm.DB                  { return eligibleNodeScope(db) }
