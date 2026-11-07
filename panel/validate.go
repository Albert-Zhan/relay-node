package panel

import (
	"fmt"
	"net/url"

	"dario.cat/mergo"
)

// Validate supplies defaults and rejects missing required fields before startup.
func (c *Config) Validate() error {
	if c == nil {
		return fmt.Errorf("configuration is nil")
	}
	if c.LogConfig == nil {
		c.LogConfig = getDefaultLogConfig()
	}
	if c.ConnectionConfig == nil {
		c.ConnectionConfig = getDefaultConnectionConfig()
	}
	if len(c.NodesConfig) == 0 {
		return fmt.Errorf("at least one node is required")
	}
	for i, node := range c.NodesConfig {
		if node == nil || node.ApiConfig == nil {
			return fmt.Errorf("node %d: ApiConfig is required", i)
		}
		cfg := node.ApiConfig
		switch node.PanelType {
		case "SSpanel", "NewV2board", "V2board", "PMpanel", "Proxypanel", "V2RaySocks", "GoV2Panel", "BunPanel":
		default:
			return fmt.Errorf("node %d: unsupported PanelType %q", i, node.PanelType)
		}
		switch cfg.NodeType {
		case "V2ray", "Vmess", "Vless", "Trojan", "Shadowsocks", "Shadowsocks-Plugin":
		default:
			return fmt.Errorf("node %d: unsupported NodeType %q", i, cfg.NodeType)
		}
		u, err := url.Parse(cfg.APIHost)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("node %d: ApiHost must be an HTTP(S) URL", i)
		}
		if cfg.NodeID <= 0 || cfg.NodeType == "" || cfg.Key == "" {
			return fmt.Errorf("node %d: NodeID, NodeType and ApiKey are required", i)
		}
		defaults := getDefaultControllerConfig()
		if node.ControllerConfig != nil {
			if err := mergo.Merge(defaults, node.ControllerConfig, mergo.WithOverride); err != nil {
				return err
			}
		}
		node.ControllerConfig = defaults
		if (cfg.NodeType == "Shadowsocks" || cfg.NodeType == "Shadowsocks-Plugin") && defaults.DisableIVCheck {
			return fmt.Errorf("node %d: DisableIVCheck is no longer supported by Xray-core", i)
		}
		if defaults.UpdatePeriodic <= 0 {
			return fmt.Errorf("node %d: UpdatePeriodic must be positive", i)
		}
		if cfg.Timeout < 0 || cfg.SpeedLimit < 0 || cfg.DeviceLimit < 0 {
			return fmt.Errorf("node %d: limits and timeout cannot be negative", i)
		}
		if a := defaults.AutoSpeedLimitConfig; a != nil && a.Limit > 0 && (a.LimitSpeed <= 0 || a.LimitDuration <= 0 || a.WarnTimes < 0) {
			return fmt.Errorf("node %d: invalid AutoSpeedLimitConfig", i)
		}
		if defaults.EnableREALITY && !defaults.DisableLocalREALITYConfig && defaults.REALITYConfigs == nil {
			return fmt.Errorf("node %d: REALITYConfigs is required", i)
		}
		if g := defaults.GlobalDeviceLimitConfig; g != nil && g.Enable && (g.RedisAddr == "" || g.Timeout <= 0 || g.Expiry < 3) {
			return fmt.Errorf("node %d: global device limit requires RedisAddr, Timeout > 0, Expiry >= 3", i)
		}
	}
	return nil
}
