// Package checkout reconciles authenticated gateway results with the ledger.
package checkout

import (
	"context"
	"log"
	"sort"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

type Manager struct {
	Store    *store.Store
	Gateways map[string]payments.Gateway
}

func (m *Manager) Query(ctx context.Context, a store.PaymentAttempt, source string) error {
	gateway := m.Gateways[a.Provider]
	if gateway == nil {
		return payments.ErrProvider
	}
	result, err := gateway.Query(ctx, a.Number)
	if err == nil && result.Status == "NOT_FOUND" {
		return nil
	}
	if err == nil {
		result.Checkout = ""
		err = m.Store.RecordPayment(ctx, a.ID, result, source, time.Now().UTC())
	}
	if err != nil {
		m.Store.PaymentQueryFailed(ctx, a.ID)
	}
	return err
}
func (m *Manager) Run(ctx context.Context) {
	timer := time.NewTicker(15 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-timer.C:
			func() {
				batch, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				if err := m.Reconcile(batch, now); err != nil {
					log.Print("payment reconciliation scan failed")
				}
				m.Store.DB.WithContext(batch).Where("expires_at < ?", now.Add(-24*time.Hour)).Limit(1000).Delete(&store.EmailChallenge{})
			}()
		}
	}
}

// Reconcile selects supported providers before limiting the scan. Disabled
// providers retain their original schedule so re-enabling resumes reconciliation.
func (m *Manager) Reconcile(ctx context.Context, now time.Time) error {
	providers := make([]string, 0, len(m.Gateways))
	for name, gateway := range m.Gateways {
		if gateway != nil {
			providers = append(providers, name)
		}
	}
	if len(providers) == 0 {
		return nil
	}
	sort.Strings(providers)
	var rows []store.PaymentAttempt
	if err := m.Store.DB.WithContext(ctx).Where("provider IN ?", providers).
		Where("next_check_at <= ? AND created_at > ? AND (paid_at IS NULL OR status = ?)", now, now.Add(-7*24*time.Hour), "review").
		Order("next_check_at ASC,id ASC").Limit(5).Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		claimed, err := m.Store.ClaimPaymentQuery(ctx, row.ID, now, false)
		if err != nil {
			return err
		}
		if claimed && m.Query(ctx, row, "worker") != nil {
			log.Print("payment reconciliation deferred")
		}
	}
	return nil
}
