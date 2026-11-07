package maintenance

import (
	"context"
	"log"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

// Detection uses the singleton policy's row lock and due time to coordinate replicas.
type Detection struct{ Store *store.Store }

func (d *Detection) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		_, err := d.Store.RunDetectionRetention(jobCtx, time.Now().UTC())
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Print("Detection retention cleanup failed; will retry")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
