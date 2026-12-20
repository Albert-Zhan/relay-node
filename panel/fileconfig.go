package panel

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/service/controller"
)

// Connection is everything a node needs to discover its RelayPanel configuration.
type Connection struct {
	APIHost string `mapstructure:"ApiHost"`
	Key     string `mapstructure:"ApiKey"`
	NodeID  int    `mapstructure:"NodeID"`
}

type BackendConfig struct {
	Controller     controller.Config `mapstructure:",squash"`
	RequestTimeout int               `mapstructure:"RequestTimeout"`
	RuleListPath   string            `mapstructure:"RuleListPath"`
}

// FileConfig accepts either a single connection or a Nodes list, never both.
// Protocol, port and transport deliberately have no local override.
type FileConfig struct {
	MachineID    int    `mapstructure:"MachineID"`
	MachineToken string `mapstructure:"MachineToken"`
	CoreConfig   `mapstructure:",squash"`
	Connection   `mapstructure:",squash"`
	Backend      *BackendConfig `mapstructure:"Backend"`
	Nodes        []Connection   `mapstructure:"Nodes"`
}

func (f *FileConfig) RuntimeConfig(directory string) (*Config, error) {
	var err error
	directory, err = filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	resolve := func(path string) string {
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(directory, path)
	}
	nodes := f.Nodes
	machine := f.MachineID != 0 || f.MachineToken != ""
	if machine {
		if f.ConnectionLimits != (api.ConnectionLimits{}) {
			return nil, fmt.Errorf("configure machine connection limits in RelayPanel")
		}
		if f.MachineID < 1 || len(f.MachineToken) != 64 || len(nodes) != 0 || f.NodeID != 0 || f.Key != "" {
			return nil, fmt.Errorf("machine mode requires ApiHost, MachineID and MachineToken only")
		}
		nodes = []Connection{{APIHost: f.APIHost, Key: f.MachineToken}}
	} else if f.APIHost != "" || f.Key != "" || f.NodeID != 0 {
		if len(nodes) != 0 {
			return nil, fmt.Errorf("use either ApiHost/ApiKey/NodeID or Nodes, not both")
		}
		nodes = []Connection{f.Connection}
	}
	c := &Config{CoreConfig: f.CoreConfig}
	if c.StateDir == "" {
		c.StateDir = os.Getenv("RELAY_NODE_STATE_DIR")
		if c.StateDir == "" {
			c.StateDir = "data"
		}
	}
	c.StateDir = resolve(c.StateDir)
	c.DnsConfigPath, c.RouteConfigPath = resolve(c.DnsConfigPath), resolve(c.RouteConfigPath)
	c.InboundConfigPath, c.OutboundConfigPath = resolve(c.InboundConfigPath), resolve(c.OutboundConfigPath)
	if c.LogConfig != nil {
		log := *c.LogConfig
		log.AccessPath, log.ErrorPath = resolve(log.AccessPath), resolve(log.ErrorPath)
		c.LogConfig = &log
	}
	for _, node := range nodes {
		backend := new(controller.Config)
		client := &api.Config{APIHost: node.APIHost, Key: node.Key, NodeID: node.NodeID}
		if f.Backend != nil {
			*backend = f.Backend.Controller
			client.Timeout, client.RuleListPath = f.Backend.RequestTimeout, resolve(f.Backend.RuleListPath)
		}
		backend.PushEnabled = !machine && f.WebSocket != nil && *f.WebSocket
		cfg := &NodesConfig{ApiConfig: client, ControllerConfig: backend}
		if machine {
			client.MachineID = f.MachineID
			c.Machine = cfg
		} else {
			c.NodesConfig = append(c.NodesConfig, cfg)
		}
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}
