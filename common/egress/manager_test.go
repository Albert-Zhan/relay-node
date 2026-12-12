package egress

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "github.com/xtls/xray-core/app/proxyman/inbound"
	_ "github.com/xtls/xray-core/app/proxyman/outbound"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	routingSession "github.com/xtls/xray-core/features/routing/session"
	"github.com/xtls/xray-core/infra/conf"
	_ "github.com/xtls/xray-core/proxy/blackhole"
	_ "github.com/xtls/xray-core/proxy/socks"
	"github.com/xtls/xray-core/proxy/vless"
	vlessOutbound "github.com/xtls/xray-core/proxy/vless/outbound"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	var config conf.Config
	if e := json.Unmarshal([]byte(`{"routing":{},"outbounds":[{"tag":"base","protocol":"freedom"}]}`), &config); e != nil {
		t.Fatal(e)
	}
	built, e := config.Build()
	if e != nil {
		t.Fatal(e)
	}
	server, e := core.New(built)
	if e != nil {
		t.Fatal(e)
	}
	if e = server.Start(); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { server.Close() })
	return NewManager(server, &conf.RouterConfig{}, false)
}
func testRoutingConfig() Config {
	return Config{Version: 1, Enabled: true, FailurePolicy: "block", Outbounds: []Outbound{{ID: 1, Protocol: "socks", Address: "127.0.0.1", Port: 1080}}, Rules: []Rule{{Priority: 10, MatchType: "domain_suffix", Value: "example.com", Network: "tcp,udp", OutboundID: 1}}}
}
func pick(t *testing.T, m *Manager, inbound, domain string) string {
	t.Helper()
	r, e := m.router.PickRoute(&routingSession.Context{Inbound: &session.Inbound{Tag: inbound}, Outbound: &session.Outbound{Target: net.TCPDestination(net.DomainAddress(domain), 443)}})
	if e != nil {
		t.Fatal(e)
	}
	return r.GetOutboundTag()
}

func TestAtomicRoutingIsolationAndRollback(t *testing.T) {
	m := testManager(t)
	ctx := context.Background()
	cfg := testRoutingConfig()
	if e := m.Apply(ctx, "panel|1", "node-a", cfg, false); e != nil {
		t.Fatal(e)
	}
	if e := m.Apply(ctx, "panel|2", "node-b", cfg, false); e != nil {
		t.Fatal(e)
	}
	a, b := pick(t, m, "node-a", "video.example.com"), pick(t, m, "node-b", "video.example.com")
	if a == b {
		t.Fatal("nodes share an outbound namespace")
	}
	if got := pick(t, m, "node-a", "other.test"); got != "node-a" {
		t.Fatal("default exit changed", got)
	}
	root := t.TempDir()
	t.Setenv("XRAY_LOCATION_ASSET", root)
	if e := os.WriteFile(filepath.Join(root, "geosite.dat"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(nil)
	bad := testRoutingConfig()
	bad.Geosite = &Asset{SHA256: hex.EncodeToString(sum[:])}
	bad.Rules[0].MatchType = "geosite"
	bad.Rules[0].Value = "missing-category"
	before := len(m.out.ListHandlers(ctx))
	if m.Apply(ctx, "panel|1", "node-a", bad, false) == nil {
		t.Fatal("missing category accepted")
	}
	if len(m.out.ListHandlers(ctx)) != before {
		t.Fatal("failed publication leaked handlers")
	}
	if pick(t, m, "node-a", "video.example.com") != a {
		t.Fatal("failed publication changed active routing")
	}
	if e := m.Apply(ctx, "panel|1", "node-a", Config{Version: Version, FailurePolicy: "block", Outbounds: []Outbound{}, Rules: []Rule{}}, false); e != nil {
		t.Fatal(e)
	}
	if pick(t, m, "node-b", "video.example.com") != b {
		t.Fatal("unbinding one node erased another node")
	}
	if _, e := m.router.PickRoute(&routingSession.Context{Inbound: &session.Inbound{Tag: "node-a"}, Outbound: &session.Outbound{Target: net.TCPDestination(net.DomainAddress("example.com"), 443)}}); e == nil {
		t.Fatal("unbound node still has managed rules")
	}
}

func TestMeasuredFallbackUDPAndPrivateDestination(t *testing.T) {
	m := testManager(t)
	cfg := testRoutingConfig()
	cfg.FailurePolicy = "direct"
	if e := m.Apply(context.Background(), "node", "in", cfg, false); e != nil {
		t.Fatal(e)
	}
	tag := pick(t, m, "in", "example.com")
	if selected, ok := m.Resolve(tag, false); !ok || selected != tag {
		t.Fatal("unknown health silently changed exit")
	}
	m.current.Load().targets[tag].health.Store(&Health{OutboundID: 1, CheckedAt: time.Now().Unix(), Error: "probe_failed"})
	if selected, ok := m.Resolve(tag, false); !ok || selected != "in" {
		t.Fatal("configured direct fallback not selected")
	}
	if _, ok := m.Resolve(tag, true); ok {
		t.Fatal("TCP-only outbound accepted UDP")
	}
	m.current.Load().targets[tag].health.Store(&Health{OutboundID: 1, CheckedAt: time.Now().Add(-7 * time.Minute).Unix(), Error: "probe_failed"})
	if selected, ok := m.Resolve(tag, false); !ok || selected != tag {
		t.Fatal("stale health caused direct fallback")
	}
	if m.Guard("in", net.TCPDestination(net.LocalHostIP, 443)) {
		t.Fatal("managed proxy bypassed private destination guard")
	}
	if !m.Guard("in", net.TCPDestination(net.ParseAddress("9.9.9.9"), 443)) {
		t.Fatal("public target blocked")
	}
}

func TestRollbackReusesDrainingHandlersAndConcurrentReaders(t *testing.T) {
	m := testManager(t)
	ctx := context.Background()
	cfg := testRoutingConfig()
	if e := m.Apply(ctx, "node", "in", cfg, false); e != nil {
		t.Fatal(e)
	}
	original := pick(t, m, "in", "example.com")
	next := testRoutingConfig()
	next.Rules[0].Priority = 20
	if e := m.Apply(ctx, "node", "in", next, false); e != nil {
		t.Fatal(e)
	}
	if e := m.Apply(ctx, "node", "in", cfg, false); e != nil {
		t.Fatal(e)
	}
	for i := range m.retired {
		m.retired[i].at = time.Now().Add(-6 * time.Minute)
	}
	m.collectRetired()
	if m.out.GetHandler(original) == nil {
		t.Fatal("rollback's active outbound was closed as retired")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			_, _ = m.router.PickRoute(&routingSession.Context{Inbound: &session.Inbound{Tag: "in"}, Outbound: &session.Outbound{Target: net.TCPDestination(net.DomainAddress("example.com"), 443)}})
		}
	}()
	for i := 0; i < 10; i++ {
		if e := m.Apply(ctx, "node", "in", next, false); e != nil {
			t.Fatal(e)
		}
		if e := m.Apply(ctx, "node", "in", cfg, false); e != nil {
			t.Fatal(e)
		}
	}
	wg.Wait()
	m.conflict = true
	if m.Apply(ctx, "other", "other-in", cfg, false) == nil {
		t.Fatal("local configuration conflict ignored")
	}
}

func TestVLESSVisionIsPassedToCore(t *testing.T) {
	o := Outbound{ID: 1, Protocol: "vless", Address: "example.com", Port: 443, UUID: "11111111-1111-4111-8111-111111111111", Security: "tls", ServerName: "example.com", Flow: "xtls-rprx-vision"}
	config, err := BuildOutbound(o, "vision")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := config.ProxySettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	account, err := proxy.(*vlessOutbound.Config).Vnext.User.Account.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	if account.(*vless.Account).Flow != "xtls-rprx-vision" {
		t.Fatal("configured Vision flow was dropped")
	}
}
