package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OperationsSettings struct {
	ID                  uint64    `gorm:"primaryKey" json:"-"`
	AlertsEnabled       bool      `json:"alerts_enabled"`
	GraceSeconds        int       `json:"grace_seconds"`
	NodeGroupIDsJSON    string    `gorm:"column:node_group_ids" json:"-"`
	FinanceGroupIDsJSON string    `gorm:"column:finance_group_ids" json:"-"`
	NodeGroupIDs        []uint64  `gorm:"-" json:"node_group_ids"`
	FinanceGroupIDs     []uint64  `gorm:"-" json:"finance_group_ids"`
	DailyFinance        bool      `json:"daily_finance"`
	WeeklyFinance       bool      `json:"weekly_finance"`
	MonthlyFinance      bool      `json:"monthly_finance"`
	ReportHourUTC       int       `json:"report_hour_utc"`
	Version             int64     `json:"version"`
	UpdatedAt           time.Time `json:"updated_at"`
}

func OperationsSettingsTx(tx *gorm.DB) (OperationsSettings, error) {
	var p OperationsSettings
	err := tx.First(&p, 1).Error
	if err == nil {
		err = json.Unmarshal([]byte(p.NodeGroupIDsJSON), &p.NodeGroupIDs)
	}
	if err == nil {
		err = json.Unmarshal([]byte(p.FinanceGroupIDsJSON), &p.FinanceGroupIDs)
	}
	return p, err
}
func (s *Store) OperationsPolicy(ctx context.Context) (OperationsSettings, error) {
	return OperationsSettingsTx(s.DB.WithContext(ctx))
}
func (s *Store) SaveOperationsPolicy(ctx context.Context, p OperationsSettings, actor uint64, ip string) error {
	if p.GraceSeconds < 0 || p.GraceSeconds > 3600 || p.ReportHourUTC < 0 || p.ReportHourUTC > 23 || len(p.NodeGroupIDs) > 30 || len(p.FinanceGroupIDs) > 30 {
		return commerceError("告警稳定时间须为 0–3600 秒，报告小时须为 UTC 0–23，每类最多选择 30 个群")
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old OperationsSettings
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, 1).Error; err != nil {
			return err
		}
		if old.Version != p.Version {
			return commerceError("设置已变化，请刷新后重试")
		}
		for _, ids := range [][]uint64{p.NodeGroupIDs, p.FinanceGroupIDs} {
			if len(ids) == 0 {
				continue
			}
			var count int64
			if err := tx.Model(&TelegramGroup{}).Where("id IN ? AND enabled=TRUE AND announcements=TRUE", ids).Count(&count).Error; err != nil {
				return err
			}
			if int(count) != len(ids) {
				return commerceError("所选群必须启用公告权限，且不能重复")
			}
		}
		p.ID = 1
		p.Version = old.Version + 1
		p.UpdatedAt = time.Now().UTC()
		a, _ := json.Marshal(p.NodeGroupIDs)
		b, _ := json.Marshal(p.FinanceGroupIDs)
		p.NodeGroupIDsJSON, p.FinanceGroupIDsJSON = string(a), string(b)
		if err := tx.Save(&p).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "operations.settings", "policy", ip)
	})
}

type NodeHealthState struct {
	NodeID         uint64 `gorm:"primaryKey"`
	State          string
	NotifiedState  string
	HasBeenHealthy bool
	SinceAt        time.Time
	Sequence       int64
	NextCheckAt    time.Time
	UpdatedAt      time.Time
}
type OperationEvent struct {
	ID         uint64     `json:"id"`
	Kind       string     `json:"kind"`
	NodeID     uint64     `json:"node_id"`
	Sequence   int64      `json:"-"`
	NodeState  string     `json:"node_state"`
	Title      string     `json:"title"`
	Body       string     `json:"body"`
	DedupeKey  string     `json:"-"`
	ExpandedAt *time.Time `json:"expanded_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (s *Store) ScanNodeHealth(ctx context.Context, now time.Time) error {
	p, err := s.OperationsPolicy(ctx)
	if err != nil || !p.AlertsEnabled {
		return err
	}
	var ids []uint64
	if err := s.DB.WithContext(ctx).Table("nodes n").Select("n.id").Joins("LEFT JOIN node_health_states h ON h.node_id=n.id").Where("n.deleted_at IS NULL AND (h.next_check_at IS NULL OR h.next_check_at<=?)", now).Order("COALESCE(h.next_check_at,'1970-01-01'),n.id").Limit(100).Scan(&ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.commerceTx(ctx, func(tx *gorm.DB) error {
			var n Node
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, id).Error; err != nil {
				return err
			}
			var h NodeHealthState
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&h, "node_id=?", id).Error
			fresh := errors.Is(err, gorm.ErrRecordNotFound)
			if err != nil && !fresh {
				return err
			}
			if !fresh && h.NextCheckAt.After(now) {
				return nil
			}
			var runtime NodeRuntime
			err = tx.First(&runtime, "node_id=?", id).Error
			hasRuntime := err == nil
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			healthy := hasRuntime && runtime.ListenerReady && (runtime.State == "running" || runtime.State == "degraded") && runtime.LastSeenAt.Add(time.Duration(max(180, runtime.ReportInterval*3))*time.Second).After(now)
			state := "offline"
			if healthy {
				state = "online"
			}
			if !n.Enabled || n.DeletedAt != nil {
				state = "disabled"
			}
			if fresh {
				h = NodeHealthState{NodeID: id, State: state, SinceAt: now}
				if hasRuntime && runtime.ListenerReady && state != "disabled" {
					h.HasBeenHealthy = true
					h.NotifiedState = "online"
				}
			}
			if state == "disabled" {
				h.HasBeenHealthy = false
				h.NotifiedState = ""
			}
			if state != h.State {
				h.State = state
				h.SinceAt = now
			}
			if healthy {
				h.HasBeenHealthy = true
				if h.NotifiedState == "" {
					h.NotifiedState = "online"
				}
			}
			if h.HasBeenHealthy && state != "disabled" && state != h.NotifiedState && !h.SinceAt.Add(time.Duration(p.GraceSeconds)*time.Second).After(now) {
				h.Sequence++
				title := "节点离线：" + n.Name
				kind := "node_offline"
				body := "节点监听未就绪或运行上报已过期，请登录后台查看运行状态。"
				if state == "online" {
					title = "节点恢复上线：" + n.Name
					kind = "node_online"
					body = "节点监听及运行上报已恢复。"
				}
				event := OperationEvent{Kind: kind, NodeID: id, Sequence: h.Sequence, NodeState: state, Title: clipText(strings.Join(strings.Fields(title), " "), 150), Body: body, DedupeKey: fmt.Sprintf("node-health:%d:%d", id, h.Sequence), CreatedAt: now}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&event).Error; err != nil {
					return err
				}
				h.NotifiedState = state
			}
			h.NextCheckAt = now.Add(30 * time.Second)
			h.UpdatedAt = now
			return tx.Save(&h).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
