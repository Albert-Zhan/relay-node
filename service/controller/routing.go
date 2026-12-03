package controller

import (
	"context"
	"errors"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
)

func (c *Controller) fetchRouting() error {
	if c.nodeInfo.RoutingVersion != 1 {
		return nil
	}
	client, ok := c.apiClient.(api.RoutingClient)
	if !ok || c.dispatcher.Egress == nil {
		return errors.New("managed routing requires updated node components")
	}
	bundle, err := client.GetRouting()
	if err != nil {
		return err
	}
	if err = c.dispatcher.Egress.Validate(c.ctx, c.Identity(), c.Tag, bundle.Config, c.config.AllowPrivateIP); err != nil {
		return err
	}
	c.routingConfig = &bundle.Config
	return nil
}

// The configuration worker calls this after node synchronization, so listener
// changes and managed routing changes cannot race each other.
func (c *Controller) syncRouting() {
	c.mu.Lock()
	supported := c.nodeInfo != nil && c.nodeInfo.RoutingVersion == 1 && !c.suspended
	client, ok := c.requestClient(c.ctx).(api.RoutingClient)
	c.mu.Unlock()
	if !supported || !ok {
		return
	}
	bundle, err := client.GetRouting()
	if err != nil {
		c.mu.Lock()
		c.routingError = "routing_fetch_failed"
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	tag, identity, allow := c.Tag, c.Identity(), c.config.AllowPrivateIP
	c.mu.Unlock()
	if c.dispatcher.Egress == nil {
		err = errors.New("routing manager missing")
	} else {
		err = c.dispatcher.Egress.Apply(c.ctx, identity, tag, bundle.Config, allow)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.routingError = "routing_apply_failed"
		c.logger.WithError(err).Warn("Managed routing update rejected; retaining the previous snapshot")
		return
	}
	c.routingConfig = &bundle.Config
	c.appliedRoutingRevision = bundle.Revision
	c.routingError = ""
}

func (c *Controller) runEgress() {
	defer c.wg.Done()
	interval := time.Duration(max(15, c.config.UpdatePeriodic)) * time.Second
	timer := time.NewTicker(interval)
	defer timer.Stop()
	type pendingResult struct {
		result  egress.ProbeResult
		expires int64
	}
	pending := map[string]pendingResult{}
	for {
		c.mu.Lock()
		supported := c.nodeInfo != nil && c.nodeInfo.RoutingVersion == 1 && !c.suspended
		identity := c.Identity()
		c.mu.Unlock()
		if supported && c.dispatcher.Egress != nil {
			client, ok := c.requestClient(c.ctx).(api.RoutingClient)
			if ok {
				for id, p := range pending {
					if time.Now().Unix() > p.expires {
						delete(pending, id)
						continue
					}
					if client.ReportProbeResult(p.result) == nil {
						delete(pending, id)
					}
				}
				jobs, err := client.GetProbeJobs()
				if err == nil {
					for _, job := range jobs {
						if _, exists := pending[job.ID]; exists || job.ExpiresAt <= time.Now().Unix() {
							continue
						}
						ctx, cancel := context.WithDeadline(c.ctx, time.Unix(job.ExpiresAt, 0))
						h := c.dispatcher.Egress.Probe(ctx, job)
						cancel()
						if c.ctx.Err() != nil {
							return
						}
						result := egress.ProbeResult{JobID: job.ID, Health: h}
						if client.ReportProbeResult(result) != nil {
							pending[job.ID] = pendingResult{result, job.ExpiresAt}
						}
					}
				}
				c.dispatcher.Egress.Check(c.ctx, identity)
			}
		}
		select {
		case <-c.ctx.Done():
			return
		case <-timer.C:
		}
	}
}
