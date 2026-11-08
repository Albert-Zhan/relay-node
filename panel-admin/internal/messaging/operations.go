package messaging

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (m *Manager) ScanOperations(ctx context.Context, now time.Time) error {
	now = now.UTC()
	if err := m.Store.ScanNodeHealth(ctx, now); err != nil {
		return err
	}
	p, err := m.Store.OperationsPolicy(ctx)
	if err != nil {
		return err
	}
	if now.Hour() < p.ReportHourUTC {
		return nil
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for _, period := range []struct {
		kind     string
		enabled  bool
		from, to time.Time
	}{{"daily", p.DailyFinance, day.AddDate(0, 0, -1), day}, {"weekly", p.WeeklyFinance, day.AddDate(0, 0, -(int(day.Weekday())+6)%7-7), day.AddDate(0, 0, -(int(day.Weekday())+6)%7)}, {"monthly", p.MonthlyFinance, time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC), time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)}} {
		if !period.enabled {
			continue
		}
		key := "finance:" + period.kind + ":" + period.from.Format("20060102")
		var count int64
		if err := m.Store.DB.WithContext(ctx).Model(&store.OperationEvent{}).Where("dedupe_key=?", key).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		r, err := m.Store.Finance(ctx, period.from.Format("2006-01-02"), period.to.AddDate(0, 0, -1).Format("2006-01-02"))
		if err != nil {
			return err
		}
		names := map[string]string{"daily": "日报", "weekly": "周报", "monthly": "月报"}
		event := store.OperationEvent{Kind: "finance_" + period.kind, Title: "财务" + names[period.kind], Body: store.FinanceBody(r), DedupeKey: key, CreatedAt: now}
		if err = m.Store.DB.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&event).Error; err != nil {
			return err
		}
	}
	return nil
}
func (m *Manager) ExpandOperations(ctx context.Context, now time.Time) error {
	return m.Store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := store.OperationsSettingsTx(tx)
		if err != nil {
			return err
		}
		var rows []store.OperationEvent
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("expanded_at IS NULL").Order("id").Limit(50).Find(&rows).Error; err != nil {
			return err
		}
		for _, e := range rows {
			groups := p.NodeGroupIDs
			if e.NodeID == 0 {
				groups = p.FinanceGroupIDs
			}
			if operationEnabled(p, e) {
				if m.Mail != nil {
					for _, email := range m.Config.OperationsEmails {
						if err := m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{Channel: "email", Action: "operations", Priority: 15, DedupeKey: fmt.Sprintf("ops:%d:email:%s", e.ID, secret.Hash(email)), ExpiresAt: now.Add(3 * 24 * time.Hour)}, Payload{EventID: e.ID, Email: email}); err != nil {
							return err
						}
					}
				}
				if m.Bot != nil {
					for _, id := range groups {
						var g store.TelegramGroup
						if err := tx.First(&g, "id=? AND enabled=TRUE AND announcements=TRUE", id).Error; err != nil {
							if err == gorm.ErrRecordNotFound {
								continue
							}
							return err
						}
						if err := m.Store.QueueDeliveryTx(tx, store.NotificationDelivery{GroupID: id, Channel: "telegram", Action: "operations", Priority: 15, DedupeKey: fmt.Sprintf("ops:%d:group:%d", e.ID, id), ExpiresAt: now.Add(24 * time.Hour)}, Payload{EventID: e.ID, Version: g.Version}); err != nil {
							return err
						}
					}
				}
			}
			if err := tx.Model(&e).Update("expanded_at", now).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func operationEnabled(p store.OperationsSettings, e store.OperationEvent) bool {
	switch e.Kind {
	case "node_offline", "node_online":
		return p.AlertsEnabled
	case "finance_daily":
		return p.DailyFinance
	case "finance_weekly":
		return p.WeeklyFinance
	case "finance_monthly":
		return p.MonthlyFinance
	}
	return false
}
func (m *Manager) deliverOperation(ctx context.Context, row store.NotificationDelivery, now time.Time) error {
	var payload Payload
	if err := m.Store.DeliveryPayload(row, &payload); err != nil {
		return err
	}
	var event store.OperationEvent
	db := m.Store.DB.WithContext(ctx)
	if err := db.First(&event, payload.EventID).Error; err != nil {
		return err
	}
	policy, err := m.Store.OperationsPolicy(ctx)
	if err != nil {
		return err
	}
	if !operationEnabled(policy, event) {
		return errCancel
	}
	if event.NodeID > 0 {
		var state store.NodeHealthState
		var node store.Node
		if err = db.First(&node, "id=? AND enabled=TRUE AND deleted_at IS NULL", event.NodeID).Error; err != nil {
			return err
		}
		if err = db.First(&state, "node_id=?", event.NodeID).Error; err != nil {
			return err
		}
		if state.Sequence != event.Sequence || state.State != event.NodeState {
			return errCancel
		}
	}
	text := event.Title + "\n\n" + event.Body + "\n\n" + m.Config.PublicURL + "/admin"
	if row.Channel == "email" {
		if m.Mail == nil || !slices.Contains(m.Config.OperationsEmails, payload.Email) {
			return errCancel
		}
		return m.Mail.Send(ctx, payload.Email, event.Title, text)
	}
	groups := policy.NodeGroupIDs
	if event.NodeID == 0 {
		groups = policy.FinanceGroupIDs
	}
	if !slices.Contains(groups, row.GroupID) {
		return errCancel
	}
	var g store.TelegramGroup
	if err = db.First(&g, "id=? AND enabled=TRUE AND announcements=TRUE", row.GroupID).Error; err != nil {
		return err
	}
	if g.Version != payload.Version {
		return errCancel
	}
	return m.send(ctx, g.ChatID, text, nil)
}
