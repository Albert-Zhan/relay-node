package cmd

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"time"

	"github.com/Albert-Zhan/relay-node/panel"
)

// Resolve before requesting the license, then use these exact addresses for
// panel requests so a later DNS answer cannot change the socket destination.
func resolvePanelIPs(ctx context.Context, cfg *panel.Config, lookup func(context.Context, string, string) ([]netip.Addr, error)) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	byHost := make(map[string][]netip.Addr)
	var all []netip.Addr
	for i, node := range cfg.NodesConfig {
		u, err := url.Parse(node.ApiConfig.APIHost)
		if err != nil || u.Hostname() == "" {
			return nil, fmt.Errorf("node %d: invalid ApiHost", i+1)
		}
		host := u.Hostname()
		ips, ok := byHost[host]
		if !ok {
			if ip, err := netip.ParseAddr(host); err == nil {
				ips = []netip.Addr{ip}
			} else {
				resolved, err := lookup(ctx, "ip", host)
				if err != nil || len(resolved) == 0 {
					return nil, fmt.Errorf("node %d: ApiHost did not resolve to an IPv4 or IPv6 address", i+1)
				}
				ips = resolved
			}
			for j, ip := range ips {
				ip = ip.Unmap()
				if ip.Zone() != "" || !(ip.IsGlobalUnicast() || ip.IsLoopback()) {
					return nil, fmt.Errorf("node %d: ApiHost has an invalid panel IP address", i+1)
				}
				ips[j] = ip
			}
			slices.SortFunc(ips, netip.Addr.Compare)
			ips = slices.Compact(ips)
			byHost[host] = ips
			all = append(all, ips...)
		}
		node.ApiConfig.PanelIPs = ips
	}
	slices.SortFunc(all, netip.Addr.Compare)
	return slices.Compact(all), nil
}
