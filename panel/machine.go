package panel

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/api/relaypanel"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/service/controller"
	log "github.com/sirupsen/logrus"
)

func (c *Config) assigned(id int) *NodesConfig {
	cfg := *c.Machine.ApiConfig
	cfg.NodeID = id
	return &NodesConfig{ApiConfig: &cfg, ControllerConfig: c.Machine.ControllerConfig}
}
func (p *Panel) machineClient() *relaypanel.APIClient {
	cfg := *p.panelConfig.Machine.ApiConfig
	// Only the assigned controllers read the local rule file.
	cfg.RuleListPath = ""
	return relaypanel.New(&cfg)
}

func (p *Panel) watchMachine() {
	cfg := p.panelConfig
	if !p.Running || cfg.Machine == nil || p.stopEvents != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	client := p.machineClient()
	wake := make(chan struct{}, 1)
	if cfg.WebSocket == nil || *cfg.WebSocket {
		wg.Go(func() {
			client.Watch(ctx, func() {
				select {
				case wake <- struct{}{}:
				default:
				}
			})
		})
	}
	wg.Go(func() {
		timer := time.NewTicker(time.Duration(cfg.Machine.ControllerConfig.UpdatePeriodic) * time.Second)
		defer timer.Stop()
		for {
			pushed := false
			select {
			case <-ctx.Done():
				return
			case <-wake:
				pushed = true
			case <-timer.C:
			}
			a, err := client.Discover(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				var denied *api.NodeUnavailableError
				if !errors.As(err, &denied) {
					log.Warn("Machine discovery unavailable; retaining assignments until retry")
					continue
				}
				log.Warn("Machine authorization revoked; stopping assigned listeners")
				a = relaypanel.Assignment{Limits: &api.ConnectionLimits{}}
			}
			p.reconcile(ctx, a, pushed)
		}
	})
	p.stopEvents = func() { cancel(); wg.Wait() }
}
func (p *Panel) stopMachine() {
	if p.stopEvents != nil {
		p.stopEvents()
		p.stopEvents = nil
	}
}

// Only the supervisor owns the controller slice until stopMachine joins it.
// A bad new listener is retried on the next sync without restarting healthy ones.
func (p *Panel) reconcile(ctx context.Context, a relaypanel.Assignment, pushed bool) {
	p.panelConfig.ConnectionLimits = *a.Limits
	p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher).SetLimits(*a.Limits)
	wanted := map[int]bool{}
	for _, id := range a.NodeIDs {
		wanted[id] = true
	}
	keep := make([]*controller.Controller, 0, len(a.NodeIDs))
	for _, c := range p.controllers {
		if wanted[c.NodeID()] {
			delete(wanted, c.NodeID())
			if pushed {
				c.Refresh()
			}
			keep = append(keep, c)
		} else {
			if err := c.Detach(); err != nil {
				log.WithField("node", c.NodeID()).Warn("Node detached with pending cleanup or reports")
			}
			p.savePending(c)
		}
	}
	p.controllers = keep
	for _, id := range a.NodeIDs {
		if ctx.Err() != nil {
			return
		}
		if !wanted[id] {
			continue
		}
		cfg := p.panelConfig.assigned(id)
		c := controller.New(p.Server, newClient(cfg), cfg.ControllerConfig)
		c.SetTrafficQueue(p.trafficQueue)
		p.adoptPending(c)
		if err := c.Start(); err != nil {
			c.Detach()
			p.savePending(c)
			log.WithField("node", id).WithError(err).Warn("Assigned node not ready; will retry")
			continue
		}
		p.controllers = append(p.controllers, c)
	}
}
