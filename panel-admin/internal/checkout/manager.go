// Package checkout reconciles authenticated gateway results with the ledger.
package checkout

import (
	"context"
	"log"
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
				var rows []store.PaymentAttempt
				err := m.Store.DB.WithContext(batch).Where("next_check_at <= ? AND created_at > ? AND (paid_at IS NULL OR status = ?)", now, now.Add(-7*24*time.Hour), "review").Order("next_check_at ASC").Limit(5).Find(&rows).Error
				if err != nil {
					log.Print("payment reconciliation scan failed")
					return
				}
				for _, row := range rows {
					if batch.Err() != nil {
						return
					}
					if m.Gateways[row.Provider] == nil {
						continue
					}
					claimed, err := m.Store.ClaimPaymentQuery(batch, row.ID, now, false)
					if err == nil && claimed {
						if m.Query(batch, row, "worker") != nil {
							log.Print("payment reconciliation deferred")
						}
					}
				}
				m.Store.DB.WithContext(batch).Where("expires_at < ?", now.Add(-24*time.Hour)).Limit(1000).Delete(&store.EmailChallenge{})
			}()
		}
	}
}
