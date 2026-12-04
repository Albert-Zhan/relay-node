package panel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/api/sspanel"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
	"github.com/Albert-Zhan/relay-node/service/controller"
	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/transport/internet"
)

func newClient(node *NodesConfig) api.API {
	return sspanel.New(node.ApiConfig)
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
	p := New(config)
	server, err := p.loadCore(config)
	if err != nil {
		return err
	}
	return server.Close()
}

func (p *Panel) prepare(snapshots []controller.Snapshot) error {
	if err := p.lifetime.Err(); err != nil {
		return err
	}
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
		for i, node := range p.panelConfig.NodesConfig {
			client := newClient(node)
			c := controller.New(server, client, node.ControllerConfig)
			p.controllers = append(p.controllers, c)
			if err := c.PrepareContext(p.lifetime); err != nil {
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
	return p.start()
}

func (p *Panel) start() error {
	if p.Running {
		return nil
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
	if err := p.lifetime.Err(); err != nil {
		p.close()
		return err
	}
	p.activateDialer()
	if err := p.Server.Start(); err != nil {
		p.close()
		return err
	}
	for _, c := range p.controllers {
		c.AdoptTraffic(p.pending[c.Identity()])
		c.AdoptAudit(p.pendingAudits[c.Identity()], p.pendingAuditDrops[c.Identity()])
		delete(p.pendingAudits, c.Identity())
		delete(p.pendingAuditDrops, c.Identity())
		delete(p.pending, c.Identity())
		if err := c.StartContext(p.lifetime); err != nil {
			p.close()
			return err
		}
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
	if p.pending == nil {
		p.pending = make(map[string][]api.UserTraffic)
	}
	if p.pendingAudits == nil {
		p.pendingAudits = map[string][]api.DetectResult{}
	}
	if p.pendingAuditDrops == nil {
		p.pendingAuditDrops = map[string]int64{}
	}
	var errs []error
	for _, c := range p.controllers {
		errs = append(errs, c.Close())
		p.pending[c.Identity()] = append(p.pending[c.Identity()], c.PendingTraffic()...)
		rows, dropped := c.PendingAudit()
		p.pendingAudits[c.Identity()] = append(p.pendingAudits[c.Identity()], rows...)
		const max = int64(1<<63 - 1)
		if dropped > max-p.pendingAuditDrops[c.Identity()] {
			p.pendingAuditDrops[c.Identity()] = max
		} else {
			p.pendingAuditDrops[c.Identity()] += dropped
		}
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
	candidate := NewWithContext(p.lifetime, config)
	if err := candidate.Prepare(); err != nil {
		p.activateDialer()
		return fmt.Errorf("reload rejected: %w", err)
	}
	for _, c := range candidate.controllers {
		if c.RoutingPending() {
			candidate.Close()
			p.activateDialer()
			return fmt.Errorf("reload rejected: managed routing is unavailable for node %s", c.Identity())
		}
	}
	p.activateDialer()
	oldConfig := p.panelConfig
	snapshots := make([]controller.Snapshot, 0, len(p.controllers))
	for _, s := range p.controllers {
		snapshots = append(snapshots, s.Snapshot())
	}
	if err := p.close(); err != nil {
		log.WithError(err).Warn("Closing old instance during reload")
	}
	candidate.pending = p.pending
	candidate.pendingAudits = p.pendingAudits
	candidate.pendingAuditDrops = p.pendingAuditDrops
	if err := candidate.Start(); err != nil {
		rollback := NewWithContext(p.lifetime, oldConfig)
		rollback.pending = candidate.pending
		rollback.pendingAudits = candidate.pendingAudits
		rollback.pendingAuditDrops = candidate.pendingAuditDrops
		if restoreErr := rollback.prepare(snapshots); restoreErr != nil {
			return errors.Join(fmt.Errorf("activate reload: %w", err), fmt.Errorf("prepare rollback: %w", restoreErr))
		}
		restoreErr := rollback.Start()
		p.adopt(rollback)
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
	p.trafficQueue = other.trafficQueue
	p.pendingAudits = other.pendingAudits
	p.pendingAuditDrops = other.pendingAuditDrops
	p.Running, p.prepared, p.pending = other.Running, other.prepared, other.pending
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
