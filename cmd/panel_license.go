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
	node := cfg.Machine
	u, err := url.Parse(node.ApiConfig.APIHost)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid ApiHost")
	}
	host := u.Hostname()
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = lookup(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, fmt.Errorf("ApiHost cannot resolve panel IP")
		}
	}
	for j, ip := range ips {
		ip = ip.Unmap()
		if ip.Zone() != "" || !(ip.IsGlobalUnicast() || ip.IsLoopback()) {
			return nil, fmt.Errorf("invalid panel IP")
		}
		ips[j] = ip
	}
	slices.SortFunc(ips, netip.Addr.Compare)
	node.ApiConfig.PanelIPs = slices.Compact(ips)
	return node.ApiConfig.PanelIPs, nil
}
