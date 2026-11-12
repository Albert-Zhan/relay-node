package sspanel

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/go-resty/resty/v2"
)

func pinPanelTransport(client *resty.Client, cfg *api.Config) error {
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
	base, err := client.Transport()
	if err != nil {
		return err
	}
	transport := base.Clone()
	transport.Proxy = nil
	transport.DialTLSContext = nil
	transport.DialTLS = nil
	ips := slices.Clone(cfg.PanelIPs)
	dialer := &net.Dialer{KeepAlive: 30 * time.Second}
	timeout := client.GetClient().Timeout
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
	client.SetTransport(transport).SetRedirectPolicy(resty.NoRedirectPolicy())
	return nil
}
