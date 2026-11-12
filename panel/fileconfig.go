package panel

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/mylego"
	"github.com/Albert-Zhan/relay-node/service/controller"
)

// Connection is everything a node needs to discover its SSPanel configuration.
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
	CoreConfig  `mapstructure:",squash"`
	Connection  `mapstructure:",squash"`
	LicenseCode string         `mapstructure:"LicenseCode"`
	Backend     *BackendConfig `mapstructure:"Backend"`
	Nodes       []Connection   `mapstructure:"Nodes"`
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
	if f.APIHost != "" || f.Key != "" || f.NodeID != 0 {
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
		if backend.CertConfig == nil {
			certDir := filepath.Join(directory, "certs", strconv.Itoa(node.NodeID))
			backend.CertConfig = &mylego.CertConfig{CertMode: "file", CertFile: filepath.Join(certDir, "fullchain.pem"), KeyFile: filepath.Join(certDir, "privkey.pem")}
		} else {
			certificate := *backend.CertConfig
			certificate.CertFile, certificate.KeyFile = resolve(certificate.CertFile), resolve(certificate.KeyFile)
			backend.CertConfig = &certificate
		}
		c.NodesConfig = append(c.NodesConfig, &NodesConfig{ApiConfig: client, ControllerConfig: backend})
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}
