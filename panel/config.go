package panel

import (
	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/service/controller"
)

// CoreConfig holds machine-level settings shared by all nodes in a process.
type CoreConfig struct {
	ConnectionLimits     api.ConnectionLimits `mapstructure:"ConnectionLimits"`
	WebSocket            *bool                `mapstructure:"WebSocket"`
	AuditQueueLimitMiB   int                  `mapstructure:"AuditQueueLimitMiB"`
	StateDir             string               `mapstructure:"StateDir"`
	TrafficQueueLimitMiB int                  `mapstructure:"TrafficQueueLimitMiB"`
	LogConfig            *LogConfig           `mapstructure:"Log"`
	DnsConfigPath        string               `mapstructure:"DnsConfigPath"`
	InboundConfigPath    string               `mapstructure:"InboundConfigPath"`
	OutboundConfigPath   string               `mapstructure:"OutboundConfigPath"`
	RouteConfigPath      string               `mapstructure:"RouteConfigPath"`
	ConnectionConfig     *ConnectionConfig    `mapstructure:"ConnectionConfig"`
}

// Config is the validated runtime configuration, separate from the file schema.
type Config struct {
	CoreConfig
	NodesConfig []*NodesConfig
	Machine     *NodesConfig
}

type NodesConfig struct {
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
