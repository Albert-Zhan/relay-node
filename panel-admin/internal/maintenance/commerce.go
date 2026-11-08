package maintenance

import (
	"context"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"log"
	"time"
)

type Commerce struct{ Store *store.Store }

func (c *Commerce) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		work, cancel := context.WithTimeout(ctx, 25*time.Second)
		if err := c.Store.RunNodeTrafficCycles(work, time.Now().UTC()); err != nil {
			log.Print("node traffic cycle processing deferred")
		}
		// Bounded catch-up; due rows remain discoverable after a restart.
		for batch := 0; batch < 10; batch++ {
			n, err := c.Store.RunCommerce(work, time.Now().UTC())
			if err != nil {
				if ctx.Err() == nil {
					log.Print("Commerce cycle processing failed; will retry")
				}
				break
			}
			if n < 100 {
				break
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
