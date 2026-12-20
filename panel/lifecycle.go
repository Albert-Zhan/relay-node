package panel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/api/relaypanel"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
	"github.com/Albert-Zhan/relay-node/service/controller"
	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/transport/internet"
)

func (p *Panel) newClient(node *NodesConfig) api.API {
	cfg := *node.ApiConfig
	if node.ControllerConfig.DisableGetRule {
		cfg.RuleListPath = ""
	}
	client := relaypanel.New(&cfg)
	if cfg.MachineID != 0 && (p.panelConfig.WebSocket == nil || *p.panelConfig.WebSocket) {
		client.UseControl(p.control)
	} else if !node.ControllerConfig.PushEnabled {
		client.UseControl(nil)
	}
	return client
}

func (p *Panel) Prepare() error {
	p.access.Lock()
	defer p.access.Unlock()
	return p.prepare(nil)
}

// Check validates local Xray configuration without fetching panel state.
func Check(config *Config) error {
	if err := config.Validate(); err != nil {
		return err
	}
	checked := make(map[string]bool)
	for i, node := range config.connections() {
		path := node.ApiConfig.RuleListPath
		if node.ControllerConfig.DisableGetRule || path == "" || checked[path] {
			continue
		}
		if _, err := api.ReadLocalRules(path); err != nil {
			// A regexp error can contain the entire local pattern.
			return fmt.Errorf("node %d: cannot read or compile RuleListPath %q", i, path)
		}
		checked[path] = true
	}
	p := New(config)
	server, err := p.loadCore(config)
	if err != nil {
		return err
	}
	return server.Close()
}

func (p *Panel) prepare(snapshots []controller.Snapshot) error {
	if p.prepared {
		return nil
	}
	if err := p.panelConfig.Validate(); err != nil {
		return err
	}
	server, err := p.loadCore(p.panelConfig)
	if err != nil {
		return err
	}
	p.Server = server
	fail := func(err error) error { p.close(); return err }
	if snapshots != nil {
		for _, s := range snapshots {
			p.controllers = append(p.controllers, controller.Restore(server, s))
		}
	} else {
		nodes := p.panelConfig.NodesConfig
		if p.panelConfig.Machine != nil {
			a, err := p.machineClient().Discover(context.Background())
			if err != nil {
				return fail(fmt.Errorf("machine discovery: %w", err))
			}
			p.panelConfig.ConnectionLimits = *a.Limits
			server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher).SetLimits(*a.Limits)
			for _, id := range a.NodeIDs {
				nodes = append(nodes, p.panelConfig.assigned(id))
			}
		}
		for i, node := range nodes {
			client := p.newClient(node)
			c := controller.New(server, client, node.ControllerConfig)
			p.controllers = append(p.controllers, c)
			if err := c.Prepare(); err != nil {
				return fail(fmt.Errorf("node %d: %w", i, err))
			}
			if err := c.ReserveListener(); err != nil {
				return fail(fmt.Errorf("node %d: %w", i, err))
			}
		}
	}
	p.prepared = true
	return nil
}

func (p *Panel) Start() error {
	p.access.Lock()
	defer p.access.Unlock()
	err := p.start()
	if err == nil {
		p.watchMachine()
	}
	return err
}

func (p *Panel) start() error {
	if p.Running {
		return nil
	}
	coldMachine := !p.prepared && p.panelConfig.Machine != nil
	var initial relaypanel.Assignment
	if coldMachine {
		if err := p.panelConfig.Validate(); err != nil {
			return err
		}
		var err error
		initial, err = p.machineClient().Discover(context.Background())
		if err != nil {
			return fmt.Errorf("machine discovery: %w", err)
		}
		p.panelConfig.ConnectionLimits = *initial.Limits
		// Dynamic cold start installs each listener separately. Explicit preflight
		// and config reload still validate the entire assignment before switching.
		if err := p.prepare([]controller.Snapshot{}); err != nil {
			return err
		}
	}
	if err := p.prepare(nil); err != nil {
		return err
	}
	if p.panelConfig.StateDir != "" {
		q, err := trafficqueue.Open(p.panelConfig.StateDir, int64(p.panelConfig.TrafficQueueLimitMiB)<<20, int64(p.panelConfig.AuditQueueLimitMiB)<<20)
		if err != nil {
			p.close()
			return fmt.Errorf("open traffic queue: %w", err)
		}
		p.trafficQueue = q
		for _, s := range p.controllers {
			s.SetTrafficQueue(q)
		}
	}
	p.activateDialer()
	if err := p.Server.Start(); err != nil {
		p.close()
		return err
	}
	for _, c := range p.controllers {
		p.adoptPending(c)
		if err := c.Start(); err != nil {
			p.close()
			return err
		}
	}
	if coldMachine {
		p.reconcile(context.Background(), initial, false)
	} else {
		p.publishListeners(len(p.controllers))
	}
	p.Running = true
	return nil
}

func (p *Panel) Close() error {
	p.access.Lock()
	defer p.access.Unlock()
	return p.close()
}

func (p *Panel) close() error {
	p.stopMachine()
	p.listeners.Store(nil)
	var errs []error
	errs = append(errs, controller.CloseGroup(p.controllers, false))
	for _, c := range p.controllers {
		p.savePending(c)
	}
	p.controllers = nil
	if p.trafficQueue != nil {
		errs = append(errs, p.trafficQueue.Close())
		p.trafficQueue = nil
	}
	if p.Server != nil {
		errs = append(errs, p.Server.Close())
		p.Server = nil
	}
	p.Running, p.prepared = false, false
	return errors.Join(errs...)
}

// Reload prepares new configuration while the old instance is still serving.
// Listener conflicts can still fail during activation; restore then uses cached
// node snapshots and does not depend on the panel being reachable.
func (p *Panel) Reload(config *Config) error {
	p.access.Lock()
	defer p.access.Unlock()
	if p.Running && config.StateDir != p.panelConfig.StateDir {
		return fmt.Errorf("changing StateDir requires a restart and explicit queue migration")
	}
	candidate := New(config)
	if err := candidate.Prepare(); err != nil {
		p.activateDialer()
		return fmt.Errorf("reload rejected: %w", err)
	}
	for _, c := range candidate.controllers {
		if err := c.PreflightError(); err != nil {
			candidate.Close()
			p.activateDialer()
			return fmt.Errorf("reload rejected for node %s: %w", c.Identity(), err)
		}
	}
	p.activateDialer()
	oldConfig := p.panelConfig
	// Stop synchronization before taking rollback snapshots. A concurrent
	// poll may otherwise advance the client's ETags beyond the saved users.
	p.stopMachine()
	defer p.watchMachine()
	oldControllers := p.controllers
	oldListeners := p.listeners.Load()
	if err := p.close(); err != nil {
		log.WithError(err).Warn("Closing old instance during reload")
	}
	candidate.pending = p.pending
	candidate.pendingAudits = p.pendingAudits
	candidate.pendingAuditDrops = p.pendingAuditDrops
	err := candidate.start()
	if err == nil {
		// Resources can disappear between preparation and installation. Only
		// cold starts may keep running with an inactive routing candidate.
		for _, c := range candidate.controllers {
			if c.RoutingPending() {
				err = errors.Join(fmt.Errorf("managed routing activation failed for node %s", c.Identity()), candidate.Close())
				break
			}
		}
	}
	if err != nil {
		snapshots := make([]controller.Snapshot, 0, len(oldControllers))
		for _, s := range oldControllers {
			snapshots = append(snapshots, s.Snapshot())
		}
		rollback := New(oldConfig)
		rollback.control = p.control
		rollback.pending = candidate.pending
		rollback.pendingAudits = candidate.pendingAudits
		rollback.pendingAuditDrops = candidate.pendingAuditDrops
		if restoreErr := rollback.prepare(snapshots); restoreErr != nil {
			return errors.Join(fmt.Errorf("activate reload: %w", err), fmt.Errorf("prepare rollback: %w", restoreErr))
		}
		restoreErr := rollback.start()
		p.adopt(rollback)
		// A rollback snapshot includes only installed controllers, not failed
		// assignments. Keep the original readiness target until rediscovery.
		if restoreErr == nil && oldListeners != nil {
			p.publishListeners(oldListeners.expected)
		}
		return errors.Join(fmt.Errorf("activate reload: %w", err), restoreErr)
	}
	p.adopt(candidate)
	return nil
}

func (p *Panel) activateDialer() {
	if p.Server == nil {
		return
	}
	internet.InitSystemDialer(p.Server.GetFeature(dns.ClientType()).(dns.Client),
		p.Server.GetFeature(outbound.ManagerType()).(outbound.Manager))
}

func (p *Panel) adopt(other *Panel) {
	p.panelConfig, p.Server, p.controllers = other.panelConfig, other.Server, other.controllers
	p.control = other.control
	p.trafficQueue = other.trafficQueue
	p.pendingAudits = other.pendingAudits
	p.pendingAuditDrops = other.pendingAuditDrops
	p.Running, p.prepared, p.pending = other.Running, other.prepared, other.pending
	p.listeners.Store(other.listeners.Load())
}

// Preflight fetches the real panel configuration and compiles routing and
// certificates without opening listeners or reporting a successful deployment.
func (p *Panel) Preflight() error {
	if err := p.Prepare(); err != nil {
		return err
	}
	defer p.Close()
	for i, c := range p.controllers {
		if err := c.PreflightError(); err != nil {
			return fmt.Errorf("node %d: %w", i, err)
		}
	}
	root := os.Getenv("XRAY_LOCATION_ASSET")
	if root == "" {
		root = "."
	}
	dir := filepath.Join(root, "egress-assets")
	if err := os.MkdirAll(dir, 0750); err != nil {
		return fmt.Errorf("Geo cache directory is not writable")
	}
	f, err := os.CreateTemp(dir, "preflight-*")
	if err != nil {
		return fmt.Errorf("Geo cache directory is not writable")
	}
	name := f.Name()
	defer os.Remove(name)
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil || closeErr != nil {
		return fmt.Errorf("Geo cache persistence check failed")
	}
	if p.panelConfig.StateDir != "" {
		q, err := trafficqueue.Open(p.panelConfig.StateDir, int64(p.panelConfig.TrafficQueueLimitMiB)<<20, int64(p.panelConfig.AuditQueueLimitMiB)<<20)
		if err != nil {
			return fmt.Errorf("traffic queue preflight: %w", err)
		}
		if err = q.Close(); err != nil {
			return err
		}
	}
	return nil
}

func (p *Panel) savePending(c *controller.Controller) {
	if p.pending == nil {
		p.pending = make(map[string][]api.UserTraffic)
	}
	if p.pendingAudits == nil {
		p.pendingAudits = map[string][]api.DetectResult{}
	}
	if p.pendingAuditDrops == nil {
		p.pendingAuditDrops = map[string]int64{}
	}
	if traffic := c.PendingTraffic(); len(traffic) > 0 {
		p.pending[c.Identity()] = append(p.pending[c.Identity()], traffic...)
	}
	rows, dropped := c.PendingAudit()
	if len(rows) > 0 {
		p.pendingAudits[c.Identity()] = append(p.pendingAudits[c.Identity()], rows...)
	}
	if dropped == 0 {
		return
	}
	const max = int64(1<<63 - 1)
	if dropped > max-p.pendingAuditDrops[c.Identity()] {
		p.pendingAuditDrops[c.Identity()] = max
	} else {
		p.pendingAuditDrops[c.Identity()] += dropped
	}
}
func (p *Panel) adoptPending(c *controller.Controller) {
	c.AdoptTraffic(p.pending[c.Identity()])
	c.AdoptAudit(p.pendingAudits[c.Identity()], p.pendingAuditDrops[c.Identity()])
	delete(p.pendingAudits, c.Identity())
	delete(p.pendingAuditDrops, c.Identity())
	delete(p.pending, c.Identity())
}
