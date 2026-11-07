package panel

import (
	"errors"
	"fmt"

	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/features/dns"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/transport/internet"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/api/bunpanel"
	"github.com/XrayR-project/XrayR/api/gov2panel"
	"github.com/XrayR-project/XrayR/api/newV2board"
	"github.com/XrayR-project/XrayR/api/pmpanel"
	"github.com/XrayR-project/XrayR/api/proxypanel"
	"github.com/XrayR-project/XrayR/api/sspanel"
	"github.com/XrayR-project/XrayR/api/v2raysocks"
	"github.com/XrayR-project/XrayR/service/controller"
)

func newClient(node *NodesConfig) api.API {
	switch node.PanelType {
	case "SSpanel":
		return sspanel.New(node.ApiConfig)
	case "NewV2board", "V2board":
		return newV2board.New(node.ApiConfig)
	case "PMpanel":
		return pmpanel.New(node.ApiConfig)
	case "Proxypanel":
		return proxypanel.New(node.ApiConfig)
	case "V2RaySocks":
		return v2raysocks.New(node.ApiConfig)
	case "GoV2Panel":
		return gov2panel.New(node.ApiConfig)
	case "BunPanel":
		return bunpanel.New(node.ApiConfig)
	default:
		return nil
	}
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
			p.Service = append(p.Service, controller.Restore(server, s))
		}
	} else {
		for i, node := range p.panelConfig.NodesConfig {
			client := newClient(node)
			if client == nil {
				return fail(fmt.Errorf("node %d: unsupported panel type %q", i, node.PanelType))
			}
			c := controller.New(server, client, node.ControllerConfig, node.PanelType)
			p.Service = append(p.Service, c)
			if err := c.Prepare(); err != nil {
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
	p.activateDialer()
	if err := p.Server.Start(); err != nil {
		p.close()
		return err
	}
	for _, s := range p.Service {
		c := s.(*controller.Controller)
		c.AdoptTraffic(p.pending[c.Identity()])
		delete(p.pending, c.Identity())
		if err := c.Start(); err != nil {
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
	var errs []error
	for _, s := range p.Service {
		errs = append(errs, s.Close())
		c := s.(*controller.Controller)
		p.pending[c.Identity()] = append(p.pending[c.Identity()], c.PendingTraffic()...)
	}
	p.Service = nil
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
	candidate := New(config)
	if err := candidate.Prepare(); err != nil {
		p.activateDialer()
		return fmt.Errorf("reload rejected: %w", err)
	}
	p.activateDialer()
	oldConfig := p.panelConfig
	snapshots := make([]controller.Snapshot, 0, len(p.Service))
	for _, s := range p.Service {
		snapshots = append(snapshots, s.(*controller.Controller).Snapshot())
	}
	if err := p.close(); err != nil {
		log.WithError(err).Warn("Closing old instance during reload")
	}
	candidate.pending = p.pending
	if err := candidate.Start(); err != nil {
		rollback := New(oldConfig)
		rollback.pending = candidate.pending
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
	p.panelConfig, p.Server, p.Service = other.panelConfig, other.Server, other.Service
	p.Running, p.prepared, p.pending = other.Running, other.prepared, other.pending
}
