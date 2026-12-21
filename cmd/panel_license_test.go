package cmd

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/panel"
)

func TestResolvePanelIPs(t *testing.T) {
	cfg := &panel.Config{Machine: &panel.NodeConfig{ApiConfig: &api.Config{APIHost: "https://panel.example.com"}}}
	v4 := netip.MustParseAddr("203.0.113.20")
	v6 := netip.MustParseAddr("2001:db8::20")
	literal := netip.MustParseAddr("2001:db8::30")
	calls := 0
	ips, err := resolvePanelIPs(t.Context(), cfg, func(_ context.Context, network, host string) ([]netip.Addr, error) {
		calls++
		if network != "ip" || host != "panel.example.com" {
			t.Fatalf("unexpected lookup %q %q", network, host)
		}
		return []netip.Addr{v6, netip.MustParseAddr("::ffff:203.0.113.20"), v4}, nil
	})
	if err != nil || !slices.Equal(ips, []netip.Addr{v4, v6}) || calls != 1 {
		t.Fatalf("resolved panel IPs %v in %d lookup(s), err = %v", ips, calls, err)
	}
	{
		node := cfg.Machine
		if !slices.Equal(node.ApiConfig.PanelIPs, []netip.Addr{v4, v6}) {
			t.Fatalf("dual-stack panel pinned to %v", node.ApiConfig.PanelIPs)
		}
	}
	cfg.Machine.ApiConfig.APIHost = "https://[2001:db8::30]:8443"
	_, err = resolvePanelIPs(t.Context(), cfg, nil)
	if err != nil || !slices.Equal(cfg.Machine.ApiConfig.PanelIPs, []netip.Addr{literal}) {
		t.Fatal("IPv6 literal was not pinned")
	}
}
