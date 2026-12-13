package panel

import (
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/egress"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/routing"
	routingSession "github.com/xtls/xray-core/features/routing/session"
	"github.com/xtls/xray-core/infra/conf"
)

func TestManagedEgressRealProxyPoliciesAndLiveUpdate(t *testing.T) {
	echo := echoServer(t)
	target := echo.Addr().(*net.TCPAddr).Port
	port := availablePort(t)
	hopPort := availablePort(t)
	var hopConf conf.Config
	raw, _ := json.Marshal(map[string]any{"inbounds": []any{map[string]any{"tag": "hop", "listen": "127.0.0.1", "port": hopPort, "protocol": "socks", "settings": map[string]any{"auth": "noauth"}}}, "outbounds": []any{map[string]any{"tag": "hop-direct", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}}}})
	if e := json.Unmarshal(raw, &hopConf); e != nil {
		t.Fatal(e)
	}
	built, e := hopConf.Build()
	if e != nil {
		t.Fatal(e)
	}
	hop, e := core.New(built)
	if e != nil {
		t.Fatal(e)
	}
	if e = hop.Start(); e != nil {
		t.Fatal(e)
	}
	defer hop.Close()
	initial := egress.Config{Version: 1, Enabled: true, DefaultOutboundID: 1, FailurePolicy: "block", Outbounds: []egress.Outbound{{ID: 1, Protocol: "socks", Address: "127.0.0.1", Port: hopPort}}, Rules: []egress.Rule{}}
	var uploaded, downloaded atomic.Int64
	var wanted atomic.Pointer[egress.Config]
	wanted.Store(&initial)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/node/v1/nodes/1/info":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{"sort": 11, "custom_config": map[string]any{"offset_port_node": port, "network": "tcp", "enable_vless": true}, "extensions": map[string]any{"relay_node": map[string]any{"version": 1, "routing_version": 1}}}})
		case "/api/node/v1/users":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{map[string]any{"id": 1, "uuid": testUUID, "node_iplimit": 1}}})
		case "/api/node/v1/routing":
			cfg := wanted.Load()
			json.MarshalWrite(w, egress.Bundle{Revision: cfg.Revision(), Config: *cfg})
		case "/api/node/v1/traffic":
			var input struct {
				BatchID string            `json:"batch_id"`
				Data    []api.UserTraffic `json:"data"`
			}
			if err := json.UnmarshalRead(r.Body, &input); err != nil {
				t.Error(err)
			}
			for _, row := range input.Data {
				uploaded.Add(row.Upload)
				downloaded.Add(row.Download)
			}

			json.MarshalWrite(w, map[string]any{"ok": true, "batch_id": input.BatchID})
			return
		case "/api/node/v1/probe-jobs":
			json.MarshalWrite(w, map[string]any{"items": []any{}})
		default:
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
		}
	}))
	defer server.Close()
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	tag := p.controllers[0].Tag
	conn, e := dialVLESS(t, port, target)
	if e != nil {
		t.Fatal("managed SOCKS forwarding failed", e)
	}
	defer conn.Close()
	if devices, e := manager.Limiter.GetOnlineDevice(tag); e != nil || len(*devices) != 1 {
		t.Fatal("managed egress bypassed device limiter", e)
	}
	if e := manager.RuleManager.UpdateRule(tag, []api.DetectRule{{ID: 9, Pattern: regexp.MustCompile(`127\.0\.0\.1`)}}); e != nil {
		t.Fatal(e)
	}
	if blocked, e := dialVLESS(t, port, target); e == nil {
		blocked.Close()
		t.Fatal("managed egress bypassed audit block")
	}
	manager.RuleManager.UpdateRule(tag, nil)

	// A route-only change must leave the established VLESS stream usable.
	empty := egress.Config{Version: egress.Version, FailurePolicy: "block", Outbounds: []egress.Outbound{}, Rules: []egress.Rule{}}
	wanted.Store(&empty)
	router := p.Server.GetFeature(routing.RouterType()).(routing.Router)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, e = router.PickRoute(&routingSession.Context{Inbound: &session.Inbound{Tag: tag}, Outbound: &session.Outbound{Target: xnet.TCPDestination(xnet.LocalHostIP, xnet.Port(target))}})
		if e != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e == nil {
		t.Fatal("node did not apply routing removal")
	}
	if _, e = io.WriteString(conn, "next"); e != nil {
		t.Fatal("routing update closed established stream", e)
	}
	buf := make([]byte, 4)
	if _, e = io.ReadFull(conn, buf); e != nil || string(buf) != "next" {
		t.Fatal("existing stream failed after routing update", e)
	}
	conn.Close()
	if e = hop.Close(); e != nil {
		t.Fatal(e)
	}
	if direct, e := dialVLESS(t, port, target); e != nil {
		t.Fatal("unbound node did not use local default", e)
	} else {
		direct.Close()
	}
	if e = p.Close(); e != nil {
		t.Fatal(e)
	}
	if uploaded.Load() < 12 || downloaded.Load() != 12 {
		t.Fatalf("incorrect managed traffic accounting: up=%d down=%d", uploaded.Load(), downloaded.Load())
	}
}
