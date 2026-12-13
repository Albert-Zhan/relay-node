package panel

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/xtls/xray-core/infra/conf"
	"golang.org/x/net/idna"
)

// Validate supplies defaults and rejects missing required fields before startup.
func (c *Config) Validate() error {
	if c == nil {
		return fmt.Errorf("configuration is nil")
	}
	if c.AuditQueueLimitMiB == 0 {
		c.AuditQueueLimitMiB = 64
	}
	if c.AuditQueueLimitMiB < 16 || c.AuditQueueLimitMiB > 1024 {
		return fmt.Errorf("AuditQueueLimitMiB must be 16–1024")
	}
	if c.TrafficQueueLimitMiB == 0 {
		c.TrafficQueueLimitMiB = 256
	}
	if c.TrafficQueueLimitMiB < 16 || c.TrafficQueueLimitMiB > 4096 {
		return fmt.Errorf("TrafficQueueLimitMiB must be 16–4096")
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
	seen := make(map[string]bool)
	for i, node := range c.NodesConfig {
		if node == nil || node.ApiConfig == nil {
			return fmt.Errorf("node %d: ApiConfig is required", i)
		}
		cfg := node.ApiConfig
		u, err := url.Parse(cfg.APIHost)
		if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return fmt.Errorf("node %d: ApiHost must be an HTTP(S) URL", i)
		}
		if u.Scheme == "http" && u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() {
			return fmt.Errorf("node %d: ApiHost requires HTTPS outside loopback", i)
		}
		host := u.Hostname()
		if strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) {
			asciiHost, err := idna.Lookup.ToASCII(host)
			if err != nil {
				return fmt.Errorf("node %d: invalid ApiHost domain", i)
			}
			if port := u.Port(); port != "" {
				u.Host = net.JoinHostPort(asciiHost, port)
			} else {
				u.Host = asciiHost
			}
		}
		cfg.APIHost = u.Scheme + "://" + u.Host
		if cfg.NodeID <= 0 || cfg.Key == "" {
			return fmt.Errorf("node %d: NodeID and ApiKey are required", i)
		}
		identity := fmt.Sprintf("%s|%d", cfg.APIHost, cfg.NodeID)
		if seen[identity] {
			return fmt.Errorf("node %d: duplicate RelayPanel node", i)
		}
		seen[identity] = true
		defaults := controllerConfigWithDefaults(node.ControllerConfig)
		node.ControllerConfig = defaults
		if _, err := (&conf.FreedomConfig{DomainStrategy: defaults.DNSType}).Build(); err != nil {
			return fmt.Errorf("node %d: invalid DNSType", i)
		}
		if defaults.UpdatePeriodic <= 0 || defaults.UpdatePeriodic > 86400 {
			return fmt.Errorf("node %d: UpdatePeriodic must be between 1 and 86400 seconds", i)
		}
		if cfg.Timeout < 0 || int64(cfg.Timeout) > int64((1<<63-1)/time.Second) {
			return fmt.Errorf("node %d: request timeout out of range", i)
		}
		if err := defaults.GlobalDeviceLimitConfig.Validate(); err != nil {
			return fmt.Errorf("node %d: %w", i, err)
		}
	}
	return nil
}
