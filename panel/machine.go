package panel

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/api/relaypanel"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/poll"
	"github.com/Albert-Zhan/relay-node/service/controller"
	log "github.com/sirupsen/logrus"
)

func (c *Config) assigned(id int) *NodeConfig {
	cfg := *c.Machine.ApiConfig
	cfg.NodeID = id
	return &NodeConfig{ApiConfig: &cfg, ControllerConfig: c.Machine.ControllerConfig}
}
func (p *Panel) machineClient() *relaypanel.APIClient {
	cfg := *p.panelConfig.Machine.ApiConfig
	// Only the assigned controllers read the local rule file.
	cfg.RuleListPath = ""
	client := relaypanel.New(&cfg)
	client.UseControl(p.control)
	return client
}

func (p *Panel) watchMachine() {
	cfg := p.panelConfig
	if !p.Running || p.stopEvents != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	client := p.machineClient()
	wake := make(chan struct{}, 1)
	p.wake = wake
	p.syncPush()
	wg.Go(func() {
		interval := time.Duration(cfg.Machine.ControllerConfig.UpdatePeriodic) * time.Second
		schedule := poll.New(interval, client.APIHost+"|machine|"+strconv.Itoa(client.MachineID))
		defer schedule.Stop()
		unavailable, revoked := false, false
		for {
			pushed, ok := schedule.Next(ctx, wake)
			if !ok {
				return
			}
			a, err := client.Discover(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				var denied *api.NodeUnavailableError
				if !errors.As(err, &denied) {
					if !unavailable {
						log.Warn("Machine discovery unavailable; retaining assignments until retry")
					}
					unavailable = true
					continue
				}
				if !revoked {
					log.Warn("Machine authorization revoked; stopping assigned listeners")
				}
				revoked = true
				a = relaypanel.Assignment{Limits: &api.ConnectionLimits{}}
			} else if unavailable || revoked {
				log.Info("Machine synchronization restored")
				revoked = false
				pushed = true
			}
			unavailable = false
			p.reconcile(ctx, a, pushed)
		}
	})
	p.stopEvents = func() { cancel(); wg.Wait() }
}

// A socket has its own lifetime so switching to polling does not cancel
// the supervisor, active listeners or pending reports. Called under access.
func (p *Panel) syncPush() {
	enabled := p.panelConfig.WebSocket == nil || *p.panelConfig.WebSocket
	if !enabled && p.stopPush != nil {
		p.stopPush()
		p.stopPush = nil
	}
	if !enabled || p.stopPush != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	client, wake := p.machineClient(), p.wake
	var wg sync.WaitGroup
	wg.Go(func() {
		client.Watch(ctx, func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		})
	})
	p.stopPush = func() { cancel(); wg.Wait() }
}

func (p *Panel) stopMachine() {
	if p.stopPush != nil {
		p.stopPush()
		p.stopPush = nil
	}
	if p.stopEvents != nil {
		p.stopEvents()
		p.stopEvents = nil
	}
}

// Only the supervisor owns the controller slice until stopMachine joins it.
// A bad new listener is retried on the next sync without restarting healthy ones.
func (p *Panel) reconcile(ctx context.Context, a relaypanel.Assignment, pushed bool) {
	expected := len(a.NodeIDs)
	if a.NodeIDs == nil {
		// Keep the previous caps until every revoked listener is closed.
		expected = -1
	} else if p.limits != *a.Limits {
		p.limits = *a.Limits
		p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher).SetLimits(*a.Limits)
	}
	if p.trafficQueue != nil && expected >= 0 {
		p.trafficQueue.SetNodeCount(expected)
	}
	wanted := map[int]bool{}
	for _, id := range a.NodeIDs {
		wanted[id] = true
	}
	keep := make([]*controller.Controller, 0, len(a.NodeIDs))
	var retired []*controller.Controller
	for _, c := range p.controllers {
		if wanted[c.NodeID()] {
			delete(wanted, c.NodeID())
			if pushed {
				c.Refresh()
			}
			keep = append(keep, c)
		} else {
			retired = append(retired, c)
		}
	}
	if len(retired) == 0 && len(wanted) == 0 {
		p.publishListeners(expected)
		return
	}
	// Do not mark an unchanged assignment unready on every poll or push.
	p.listeners.Store(nil)
	defer p.publishListeners(expected)
	if err := controller.CloseGroup(retired, true); err != nil {
		log.WithField("count", len(retired)).Warn("Some detached nodes have pending cleanup or reports")
	}
	for _, c := range retired {
		p.savePending(c)
	}
	p.controllers = keep
	// Keep core changes serialized. Preparation can overlap slow panel I/O
	// without starting a goroutine per assignment or changing bind priority.
	var additions []*controller.Controller
	for _, id := range a.NodeIDs {
		if wanted[id] {
			cfg := p.panelConfig.assigned(id)
			c := controller.New(p.Server, p.newClient(cfg), cfg.ControllerConfig)
			c.SetTrafficQueue(p.trafficQueue)
			additions = append(additions, c)
		}
	}
	for len(additions) > 0 && ctx.Err() == nil {
		size := min(4, len(additions))
		batch := additions[:size]
		additions = additions[size:]
		errs := make([]error, size)
		var jobs sync.WaitGroup
		for i, c := range batch {
			jobs.Go(func() { errs[i] = c.PrepareContext(ctx) })
		}
		jobs.Wait()
		for i, c := range batch {
			err := errs[i]
			if err == nil {
				err = ctx.Err()
			}
			if err == nil {
				p.adoptPending(c)
				err = c.Start()
			}
			if err != nil {
				c.Detach()
				p.savePending(c)
				if ctx.Err() == nil {
					log.WithField("node", c.NodeID()).WithError(err).Warn("Assigned node not ready; will retry")
				}
				continue
			}
			p.controllers = append(p.controllers, c)
		}
	}
}
