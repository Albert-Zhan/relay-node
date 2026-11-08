package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

type NotificationBroadcast struct {
	ID             uint64    `json:"id"`
	Kind           string    `json:"kind"`
	Title          string    `json:"title"`
	Body           string    `json:"body"`
	Audience       string    `json:"audience"`
	NodeID         uint64    `json:"node_id"`
	GroupIDs       string    `json:"-"`
	DedupeKey      string    `json:"-"`
	Status         string    `json:"status"`
	CursorUserID   uint64    `json:"-"`
	CursorGroupID  uint64    `json:"-"`
	DeliveredCount int64     `json:"delivered_count"`
	StartsAt       time.Time `json:"starts_at"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (s *Store) CreateBroadcast(ctx context.Context, row NotificationBroadcast, groupIDs []uint64, key string, actor uint64, ip string) error {
	row.Title, row.Body = strings.TrimSpace(row.Title), strings.TrimSpace(row.Body)
	if row.Title == "" || strings.ContainsAny(row.Title, "\r\n") || row.Body == "" || !validText(row.Title, 150) || !validText(row.Body, 3000) || !commerceKey.MatchString(key) || len(groupIDs) > 30 || (row.Audience != "users" && row.Audience != "groups" && row.Audience != "all") {
		return commerceError("请填写标题、正文、有效受众和请求编号")
	}
	row.ID = 0
	row.Kind = "announcement"
	row.Status = "pending"
	row.DedupeKey = "broadcast:" + key
	row.CursorUserID = 0
	row.CursorGroupID = 0
	row.DeliveredCount = 0
	row.StartsAt = time.Now().UTC()
	row.CreatedAt = row.StartsAt
	row.UpdatedAt = row.StartsAt
	raw, _ := json.Marshal(groupIDs)
	row.GroupIDs = string(raw)
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if row.NodeID > 0 {
			var n Node
			if err := tx.First(&n, row.NodeID).Error; err != nil {
				return err
			}
		}
		if len(groupIDs) > 0 {
			var n int64
			if err := tx.Model(&TelegramGroup{}).Where("id IN ? AND enabled=TRUE AND announcements=TRUE", groupIDs).Count(&n).Error; err != nil {
				return err
			}
			if int(n) != len(groupIDs) {
				return commerceError("群须先启用公告功能，群 ID 不得重复")
			}
		}
		if row.Audience != "users" && len(groupIDs) == 0 {
			return commerceError("请选择接收公告的群")
		}
		var previous NotificationBroadcast
		err := tx.First(&previous, "dedupe_key = ?", row.DedupeKey).Error
		if err == nil {
			if previous.Title != row.Title || previous.Body != row.Body || previous.Audience != row.Audience || previous.NodeID != row.NodeID || previous.GroupIDs != row.GroupIDs {
				return commerceError("请求编号已用于另一条公告")
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "notification.broadcast", fmt.Sprint(row.ID), ip)
	})
}

// Bounded transactional cursor makes broadcasts resumable after process restarts.
func (s *Store) ExpandBroadcasts(ctx context.Context, now time.Time) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var b NotificationBroadcast
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("status='pending' AND starts_at <= ?", now).Order("id").First(&b).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if b.Audience != "groups" {
			var ids []uint64
			q := tx.Table("portal_accounts a").Select("a.user_id").Joins("JOIN users u ON u.id=a.user_id").Where("a.user_id>? AND a.disabled=FALSE AND u.deleted_at IS NULL", b.CursorUserID)
			if b.NodeID > 0 {
				q = q.Where("EXISTS(SELECT 1 FROM node_users nu WHERE nu.user_id=u.id AND nu.node_id=? AND nu.enabled=TRUE)", b.NodeID)
			}
			if err := q.Order("a.user_id").Limit(100).Scan(&ids).Error; err != nil {
				return err
			}
			for _, id := range ids {
				if err := NotificationTx(tx, id, b.Kind, b.Title, b.Body, fmt.Sprintf("broadcast:%d:%d", b.ID, id)); err != nil {
					return err
				}
				b.CursorUserID = id
				b.DeliveredCount++
			}
			if len(ids) == 100 {
				return tx.Save(&b).Error
			}
		}
		if b.Audience != "users" {
			var ids []uint64
			if err := json.Unmarshal([]byte(b.GroupIDs), &ids); err != nil {
				return err
			}
			var groups []TelegramGroup
			if len(ids) > 0 {
				if err := tx.Where("id IN ? AND id>? AND enabled=TRUE AND announcements=TRUE", ids, b.CursorGroupID).Order("id").Find(&groups).Error; err != nil {
					return err
				}
			}
			for _, g := range groups {
				if err := s.QueueDeliveryTx(tx, NotificationDelivery{GroupID: g.ID, Channel: "telegram", Action: "announcement", Priority: 30, DedupeKey: fmt.Sprintf("broadcast:%d:group:%d", b.ID, g.ID), ExpiresAt: now.Add(24 * time.Hour)}, map[string]any{"version": g.Version, "text": b.Title + "\n\n" + b.Body}); err != nil {
					return err
				}
				b.CursorGroupID = g.ID
				b.DeliveredCount++
			}
		}
		b.Status = "expanded"
		return tx.Save(&b).Error
	})
}
func (s *Store) ScanMaintenanceNotifications(ctx context.Context, now time.Time) error {
	var notices []MaintenanceNotice
	if err := s.DB.WithContext(ctx).Where("enabled=TRUE AND starts_at<=? AND (ends_at IS NULL OR ends_at>?)", now, now.Add(-24*time.Hour)).Where(`NOT EXISTS(SELECT 1 FROM notification_broadcasts b WHERE b.dedupe_key=CONCAT('maintenance:',maintenance_notices.id,':',IF(ends_at IS NOT NULL AND ends_at<=?,'end','start'),':',TIMESTAMPDIFF(MICROSECOND,'1970-01-01',IF(ends_at IS NOT NULL AND ends_at<=?,ends_at,starts_at))))`, now, now).Order("id").Limit(100).Find(&notices).Error; err != nil {
		return err
	}
	for _, n := range notices {
		state := "开始"
		keyState := "start"
		at := n.StartsAt
		if n.EndsAt != nil && !n.EndsAt.After(now) {
			state = "结束"
			keyState = "end"
			at = *n.EndsAt
		}
		b := NotificationBroadcast{Kind: "maintenance", Title: clipText("维护"+state+"："+n.Title, 150), Body: n.Body, Audience: "users", NodeID: n.NodeID, GroupIDs: "[]", DedupeKey: fmt.Sprintf("maintenance:%d:%s:%d", n.ID, keyState, at.UnixMicro()), Status: "pending", StartsAt: now, CreatedAt: now, UpdatedAt: now}
		if err := s.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&b).Error; err != nil {
			return err
		}
	}
	return nil
}
