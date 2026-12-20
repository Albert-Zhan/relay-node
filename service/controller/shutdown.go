package controller

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Albert-Zhan/relay-node/common/egress"
)

func (c *Controller) Close() error { return CloseGroup([]*Controller{c}, false) }

// Detach releases one dynamically assigned node while the core stays alive.
func (c *Controller) Detach() error { return CloseGroup([]*Controller{c}, true) }

// CloseGroup is called by the single panel supervisor with distinct controllers.
// Stop local service for the entire group before the first network flush.
// The shared deadline bounds the report phase independently of node count.
func CloseGroup(group []*Controller, detach bool) error {
	if len(group) == 0 {
		return nil
	}
	for _, c := range group {
		c.lifecycle.Lock()
		defer c.lifecycle.Unlock()
		if c.cancel != nil {
			c.cancel()
		}
	}
	var errs []error
	var final []*Controller
	for _, c := range group {
		c.wg.Wait()
		c.mu.Lock()
		if c.running {
			c.running = false
			errs = append(errs, c.cleanupHandlers())
			c.collectTraffic()
			errs = append(errs, c.dispatcher.Limiter.DeleteInboundLimiter(c.Tag))
			final = append(final, c)
		} else if detach {
			// A failed installation may own partial handlers, but its plan may
			// also describe sockets which were never opened.
			for i := range c.cleanupPlans {
				errs = append(errs, c.uninstallNode(&c.cleanupPlans[i]))
			}
		}
		c.mu.Unlock()
	}
	// Spill all nodes before any network I/O. Otherwise slow peers in the
	// first reporting wave can leave later nodes' last counters only in RAM.
	for _, c := range final {
		if c.trafficQueue == nil {
			continue
		}
		c.mu.Lock()
		if !c.config.DisableUploadTraffic {
			// The flush below retries failed writes and returns any remaining error.
			_ = c.stagePendingTraffic()
		}
		_ = c.persistAudit()
		c.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pending := make([]error, len(final))
	slots := make(chan struct{}, 8)
	var workers sync.WaitGroup
	for i, c := range final {
		slots <- struct{}{}
		workers.Go(func() {
			defer func() { <-slots }()
			c.bindContext(ctx)
			// Both flush functions persist unsent rows before checking ctx.
			pending[i] = errors.Join(c.flushTrafficContext(ctx), c.flushAuditFinalContext(ctx))
			if ctx.Err() == nil {
				c.reportRuntimeContext(ctx)
			}
		})
	}
	workers.Wait()
	if detach {
		for _, c := range group {
			if c.Tag == "" {
				continue
			}
			c.dispatcher.ForgetNode(c.Tag)
			c.dispatcher.RuleManager.Forget(c.Tag)
			for _, names := range c.trafficCounters {
				c.stm.UnregisterCounter(names.uplink)
				c.stm.UnregisterCounter(names.downlink)
			}
			if mgr := c.dispatcher.Egress; mgr != nil {
				errs = append(errs, mgr.Apply(context.Background(), c.Identity(), c.Tag, egress.Config{Version: egress.Version, FailurePolicy: "block"}, false))
			}
		}
	}
	return errors.Join(append(errs, pending...)...)
}
