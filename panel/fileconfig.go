package panel

import (
	"os"
	"path/filepath"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/service/controller"
)

type BackendConfig struct {
	Controller     controller.Config `mapstructure:",squash"`
	RequestTimeout int               `mapstructure:"RequestTimeout"`
	RuleListPath   string            `mapstructure:"RuleListPath"`
}

// RelayPanel assigns all logical nodes, including single-node machines.
type FileConfig struct {
	LicenseCode  string `mapstructure:"LicenseCode"`
	MachineID    int    `mapstructure:"MachineID"`
	MachineToken string `mapstructure:"MachineToken"`
	CoreConfig   `mapstructure:",squash"`
	APIHost      string         `mapstructure:"ApiHost"`
	Backend      *BackendConfig `mapstructure:"Backend"`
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
	backend := new(controller.Config)
	client := &api.Config{APIHost: f.APIHost, Key: f.MachineToken, MachineID: f.MachineID}
	if f.Backend != nil {
		*backend = f.Backend.Controller
		client.Timeout, client.RuleListPath = f.Backend.RequestTimeout, resolve(f.Backend.RuleListPath)
	}
	c.Machine = &NodeConfig{ApiConfig: client, ControllerConfig: backend}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}
