package relaypanel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func pinPanelTransport(client *http.Client, cfg *api.Config) error {
	origin, err := url.Parse(cfg.APIHost)
	if err != nil || origin.Hostname() == "" {
		return errors.New("invalid panel origin for license IP binding")
	}
	port := origin.Port()
	if port == "" {
		port = "80"
		if origin.Scheme == "https" {
			port = "443"
		}
	}
	// Use a dedicated connection pool. Panel requests must never use a proxy,
	// resolve the hostname again, or reuse connections from a different grant.
	transport := &http.Transport{
		ForceAttemptHTTP2:   true,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	for _, ip := range cfg.PanelIPs {
		if !ip.IsValid() || ip.Zone() != "" || (origin.Scheme == "http" && !ip.IsLoopback()) {
			return errors.New("invalid licensed panel address")
		}
	}
	ips := slices.Clone(cfg.PanelIPs)
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	timeout := client.Timeout
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, dialPort, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, origin.Hostname()) || dialPort != port {
			return nil, errors.New("panel connection target differs from its licensed origin")
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		deadline, _ := ctx.Deadline()
		var last error
		for i, ip := range ips {
			budget := time.Until(deadline) / time.Duration(len(ips)-i)
			attempt, cancel := context.WithTimeout(ctx, min(budget, 2*time.Second))
			conn, err := dialer.DialContext(attempt, network, net.JoinHostPort(ip.String(), port))
			cancel()
			if err == nil {
				return conn, nil
			}
			last = err
			if ctx.Err() != nil {
				break
			}
		}
		return nil, last
	}
	// Keep the original URL so HTTP Host and HTTPS certificate verification
	// continue to use the panel domain, while dialing only approved IPs.
	client.Transport = transport
	return nil
}
