package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sync"
	"time"
	_ "time/tzdata"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RatePeriod struct {
	Days        []int `json:"days"`
	StartMinute int   `json:"start_minute"`
	EndMinute   int   `json:"end_minute"`
	RateMillis  int64 `json:"rate_millis"`
}
type NodeBillingPolicy struct {
	ID             uint64       `json:"id"`
	NodeID         uint64       `json:"node_id"`
	BaseRateMillis int64        `json:"base_rate_millis"`
	Timezone       string       `json:"timezone"`
	PeriodsJSON    string       `gorm:"column:periods" json:"-"`
	Periods        []RatePeriod `gorm:"-" json:"periods"`
	EffectiveAt    time.Time    `json:"effective_at"`
	CreatedBy      uint64       `json:"-"`
}

var billingZones sync.Map

func billingZone(name string) (*time.Location, error) {
	if v, ok := billingZones.Load(name); ok {
		return v.(*time.Location), nil
	}
	if name == "" || len(name) > 64 || name == "Local" {
		return nil, commerceError("请选择 UTC 或有效的 IANA 时区")
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, commerceError("请选择 UTC 或有效的 IANA 时区")
	}
	billingZones.Store(name, loc)
	return loc, nil
}
func ValidateBillingPolicy(p NodeBillingPolicy) error {
	if p.BaseRateMillis < 1 || p.BaseRateMillis > 100000 || len(p.Periods) > 64 {
		return commerceError("倍率须为 0.001–100，每个节点最多 64 个时段")
	}
	if _, err := billingZone(p.Timezone); err != nil {
		return err
	}
	var occupied [7][1440]bool
	for _, r := range p.Periods {
		if r.StartMinute < 0 || r.EndMinute > 1440 || r.StartMinute >= r.EndMinute || r.RateMillis < 1 || r.RateMillis > 100000 || len(r.Days) < 1 || len(r.Days) > 7 {
			return commerceError("时段须在同一天内，开始早于结束，且至少选择一个星期日")
		}
		seen := map[int]bool{}
		for _, day := range r.Days {
			if day < 0 || day > 6 || seen[day] {
				return commerceError("星期不能重复，范围为 0–6（0 为周日）")
			}
			seen[day] = true
			for minute := r.StartMinute; minute < r.EndMinute; minute++ {
				if occupied[day][minute] {
					return commerceError("同一星期的倍率时段不能重叠；跨午夜请拆分为两个时段")
				}
				occupied[day][minute] = true
			}
		}
	}
	return nil
}
func expandBillingPolicy(p *NodeBillingPolicy) error {
	p.Periods = []RatePeriod{}
	if p.PeriodsJSON != "" {
		if err := json.Unmarshal([]byte(p.PeriodsJSON), &p.Periods); err != nil {
			return err
		}
	}
	if p.Periods == nil {
		p.Periods = []RatePeriod{}
	}
	return ValidateBillingPolicy(*p)
}
func (p NodeBillingPolicy) RateAt(at time.Time) (int64, error) {
	loc, err := billingZone(p.Timezone)
	if err != nil {
		return 0, err
	}
	t := at.In(loc)
	minute := t.Hour()*60 + t.Minute()
	for _, r := range p.Periods {
		if minute < r.StartMinute || minute >= r.EndMinute {
			continue
		}
		for _, day := range r.Days {
			if day == int(t.Weekday()) {
				return r.RateMillis, nil
			}
		}
	}
	return p.BaseRateMillis, nil
}

type RateSegment struct {
	StartMinute int   `json:"start_minute"`
	EndMinute   int   `json:"end_minute"`
	RateMillis  int64 `json:"rate_millis"`
}
type RateDay struct {
	Weekday  int           `json:"weekday"`
	Segments []RateSegment `json:"segments"`
}

func (p NodeBillingPolicy) Curve() []RateDay {
	days := make([]RateDay, 7)
	for day := range 7 {
		values := [1440]int64{}
		for i := range values {
			values[i] = p.BaseRateMillis
		}
		for _, r := range p.Periods {
			for _, d := range r.Days {
				if day == d {
					for i := r.StartMinute; i < r.EndMinute; i++ {
						values[i] = r.RateMillis
					}
				}
			}
		}
		segments := []RateSegment{}
		start := 0
		for i := 1; i <= 1440; i++ {
			if i == 1440 || values[i] != values[start] {
				segments = append(segments, RateSegment{start, i, values[start]})
				start = i
			}
		}
		days[day] = RateDay{day, segments}
	}
	return days
}
func billingPolicyAtTx(tx *gorm.DB, node Node, at time.Time) (NodeBillingPolicy, error) {
	var p NodeBillingPolicy
	err := tx.Where("node_id=? AND effective_at<=?", node.ID, at).Order("effective_at DESC,id DESC").First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = tx.Where("node_id=?", node.ID).Order("effective_at ASC,id ASC").First(&p).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		p = NodeBillingPolicy{NodeID: node.ID, BaseRateMillis: node.RateMillis, Timezone: "UTC", PeriodsJSON: "[]", EffectiveAt: time.Unix(0, 0).UTC()}
		err = nil
	}
	if err == nil {
		err = expandBillingPolicy(&p)
	}
	return p, err
}
func (s *Store) NodeBillingPolicy(ctx context.Context, id uint64) (NodeBillingPolicy, error) {
	var n Node
	if err := s.DB.WithContext(ctx).First(&n, "id=? AND deleted_at IS NULL", id).Error; err != nil {
		return NodeBillingPolicy{}, err
	}
	return billingPolicyAtTx(s.DB.WithContext(ctx), n, time.Now().UTC())
}
func latestBillingPolicyTx(tx *gorm.DB, n Node) (NodeBillingPolicy, error) {
	var p NodeBillingPolicy
	err := tx.Where("node_id=?", n.ID).Order("effective_at DESC,id DESC").First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		p = NodeBillingPolicy{NodeID: n.ID, BaseRateMillis: n.RateMillis, Timezone: "UTC", PeriodsJSON: "[]", EffectiveAt: time.Unix(0, 0).UTC()}
		err = nil
	}
	if err == nil {
		err = expandBillingPolicy(&p)
	}
	return p, err
}
func (s *Store) SaveNodeBillingPolicy(ctx context.Context, id uint64, p NodeBillingPolicy, actor uint64, ip string) error {
	if p.Periods == nil {
		p.Periods = []RatePeriod{}
	}
	if err := ValidateBillingPolicy(p); err != nil {
		return err
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var n Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, "id=? AND deleted_at IS NULL", id).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		current, err := latestBillingPolicyTx(tx, n)
		if err != nil {
			return err
		}
		if current.ID != p.ID {
			return commerceError("节点计费策略已变更，请刷新后重试")
		}
		if current.EffectiveAt.After(now) {
			return commerceError("服务器时间早于最新计费策略，请核对服务器时钟")
		}
		p.ID, p.NodeID, p.EffectiveAt, p.CreatedBy = 0, id, now.UTC(), actor
		raw, err := json.Marshal(p.Periods)
		if err != nil {
			return err
		}
		p.PeriodsJSON = string(raw)
		if err = tx.Create(&p).Error; err != nil {
			return err
		}
		if err = tx.Model(&n).Updates(map[string]any{"rate_millis": p.BaseRateMillis, "updated_at": now}).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "node.billing_policy", fmt.Sprint(id), ip)
	})
}

// Existing node edits preserve the weekly schedule while changing its base rate.
func snapshotNodeBaseRate(tx *gorm.DB, n Node, changed bool, actor uint64) error {
	if !changed {
		return nil
	}
	now := time.Now().UTC()
	p, err := latestBillingPolicyTx(tx, n)
	if err != nil {
		return err
	}
	if p.EffectiveAt.After(now) {
		return commerceError("服务器时间早于最新计费策略，请核对服务器时钟")
	}
	p.ID, p.NodeID, p.BaseRateMillis, p.CreatedBy = 0, n.ID, n.RateMillis, actor
	p.EffectiveAt = now
	if err = tx.Model(&NodeBillingPolicy{}).Where("node_id=?", n.ID).Select("id").Take(&NodeBillingPolicy{}).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		p.EffectiveAt = time.Unix(0, 0).UTC()
	} else if err != nil {
		return err
	}
	return tx.Create(&p).Error
}
