package maintenance

import (
	"context"
	"log"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

type Portal struct{ Store *store.Store }

// Retain expired login metadata for 30 days, deleting only bounded batches.
func (p *Portal) Run(ctx context.Context) {
	timer := time.NewTicker(time.Hour)
	defer timer.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		work, cancel := context.WithTimeout(ctx, 10*time.Second)
		for range 10 {
			r := p.Store.DB.WithContext(work).Where("expires_at < ?", time.Now().UTC().AddDate(0, 0, -30)).Limit(1000).Delete(&store.PortalLoginSession{})
			if r.Error != nil {
				if ctx.Err() == nil {
					log.Print("portal session cleanup deferred")
				}
				break
			}
			if r.RowsAffected < 1000 {
				break
			}
		}
		if err := p.Store.DB.WithContext(work).Where("expires_at < ?", time.Now().UTC().AddDate(0, 0, -30)).Limit(1000).Delete(&store.AdminLoginSession{}).Error; err != nil && ctx.Err() == nil {
			log.Print("admin session cleanup deferred")
		}
		if err := p.Store.CleanupActivityHistory(work, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Print("user activity history cleanup deferred")
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
