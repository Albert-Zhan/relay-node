package panel

import "github.com/Albert-Zhan/relay-node/service/controller"

func getDefaultLogConfig() *LogConfig {
	return &LogConfig{
		Level:      "warning",
		AccessPath: "",
		ErrorPath:  "",
	}
}

func getDefaultConnectionConfig() *ConnectionConfig {
	return &ConnectionConfig{
		Handshake:    4,
		ConnIdle:     30,
		UplinkOnly:   2,
		DownlinkOnly: 4,
		BufferSize:   64,
	}
}

// NewFileConfig seeds file defaults before decoding so an explicit zero can
// differ from an omitted connection-policy field.
func NewFileConfig() *FileConfig {
	return &FileConfig{CoreConfig: CoreConfig{
		LogConfig: getDefaultLogConfig(), ConnectionConfig: getDefaultConnectionConfig(),
	}}
}

func controllerConfigWithDefaults(input *controller.Config) *controller.Config {
	var c controller.Config
	if input != nil {
		c = *input
	}
	if c.ListenIP == "" {
		c.ListenIP = "0.0.0.0"
	}
	if c.SendIP == "" {
		c.SendIP = "0.0.0.0"
	}
	if c.UpdatePeriodic == 0 {
		c.UpdatePeriodic = 60
	}
	if c.DNSType == "" {
		c.DNSType = "AsIs"
	}
	return &c
}
