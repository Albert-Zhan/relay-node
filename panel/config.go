package panel

import (
	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/service/controller"
)

// CoreConfig holds machine-level settings shared by all nodes in a process.
type CoreConfig struct {
	WebSocket            *bool             `mapstructure:"WebSocket"`
	AuditQueueLimitMiB   int               `mapstructure:"AuditQueueLimitMiB"`
	StateDir             string            `mapstructure:"StateDir"`
	TrafficQueueLimitMiB int               `mapstructure:"TrafficQueueLimitMiB"`
	LogConfig            *LogConfig        `mapstructure:"Log"`
	DnsConfigPath        string            `mapstructure:"DnsConfigPath"`
	InboundConfigPath    string            `mapstructure:"InboundConfigPath"`
	OutboundConfigPath   string            `mapstructure:"OutboundConfigPath"`
	RouteConfigPath      string            `mapstructure:"RouteConfigPath"`
	ConnectionConfig     *ConnectionConfig `mapstructure:"ConnectionConfig"`
}

// Config is the validated runtime configuration, separate from the file schema.
type Config struct {
	CoreConfig
	Machine *NodeConfig
}

// Validation normalizes URLs and defaults. Do not write through a caller's
// configuration while another instance is using it during reload.
func (c *Config) clone() *Config {
	if c == nil {
		return nil
	}
	next := *c
	if c.Machine != nil {
		machine := *c.Machine
		if machine.ApiConfig != nil {
			a := *machine.ApiConfig
			machine.ApiConfig = &a
		}
		next.Machine = &machine
	}
	return &next
}

type NodeConfig struct {
	ApiConfig        *api.Config
	ControllerConfig *controller.Config
}

type LogConfig struct {
	Level      string `mapstructure:"Level"`
	AccessPath string `mapstructure:"AccessPath"`
	ErrorPath  string `mapstructure:"ErrorPath"`
}

type ConnectionConfig struct {
	Handshake    uint32 `mapstructure:"handshake"`
	ConnIdle     uint32 `mapstructure:"connIdle"`
	UplinkOnly   uint32 `mapstructure:"uplinkOnly"`
	DownlinkOnly uint32 `mapstructure:"downlinkOnly"`
	BufferSize   int32  `mapstructure:"bufferSize"`
}
