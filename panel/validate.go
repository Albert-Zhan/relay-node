package panel

import (
	"encoding/hex"
	"fmt"
	"golang.org/x/net/idna"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/xtls/xray-core/infra/conf"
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
	node := c.Machine
	if node == nil || node.ApiConfig == nil || node.ApiConfig.MachineID <= 0 || node.ApiConfig.NodeID != 0 {
		return fmt.Errorf("ApiHost, MachineID and MachineToken are required")
	}
	cfg := node.ApiConfig
	if _, err := hex.DecodeString(cfg.Key); len(cfg.Key) != 64 || err != nil {
		return fmt.Errorf("invalid MachineToken")
	}
	u, err := url.Parse(cfg.APIHost)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("ApiHost must be an HTTP(S) URL")
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback() {
		return fmt.Errorf("ApiHost requires HTTPS outside loopback")
	}
	host := u.Hostname()
	if strings.ContainsFunc(host, func(r rune) bool { return r > unicode.MaxASCII }) {
		asciiHost, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return fmt.Errorf("invalid ApiHost domain")
		}
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort(asciiHost, port)
		} else {
			u.Host = asciiHost
		}
	}
	cfg.APIHost = u.Scheme + "://" + u.Host
	defaults := controllerConfigWithDefaults(node.ControllerConfig)
	node.ControllerConfig = defaults
	if _, err := (&conf.FreedomConfig{DomainStrategy: defaults.DNSType}).Build(); err != nil {
		return fmt.Errorf("invalid DNSType")
	}
	if defaults.UpdatePeriodic <= 0 || defaults.UpdatePeriodic > 86400 {
		return fmt.Errorf("UpdatePeriodic must be between 1 and 86400 seconds")
	}
	if cfg.Timeout < 0 || int64(cfg.Timeout) > int64((1<<63-1)/time.Second) {
		return fmt.Errorf("request timeout out of range")
	}
	return defaults.GlobalDeviceLimitConfig.Validate()
}
