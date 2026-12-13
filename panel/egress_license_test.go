package panel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
)

func TestLicenseCancellationStopsManagedEgressConnection(t *testing.T) {
	echo := echoServer(t)
	port, hopPort := availablePort(t), availablePort(t)
	var config conf.Config
	raw, _ := json.Marshal(map[string]any{
		"inbounds":  []any{map[string]any{"tag": "hop", "listen": "127.0.0.1", "port": hopPort, "protocol": "socks", "settings": map[string]any{"auth": "noauth"}}},
		"outbounds": []any{map[string]any{"tag": "hop-direct", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}}},
	})
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	built, err := config.Build()
	if err != nil {
		t.Fatal(err)
	}
	hop, err := core.New(built)
	if err != nil {
		t.Fatal(err)
	}
	if err := hop.Start(); err != nil {
		t.Fatal(err)
	}
	defer hop.Close()
	routing := egress.Config{Version: 1, Enabled: true, FailurePolicy: "block", DefaultOutboundID: 1, Rules: []egress.Rule{}, Outbounds: []egress.Outbound{{ID: 1, Protocol: "socks", Address: "127.0.0.1", Port: hopPort}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/node/v1/nodes/1/info":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{"sort": 11, "custom_config": map[string]any{"offset_port_node": port, "network": "tcp", "enable_vless": true}, "extensions": map[string]any{"relay_node": map[string]any{"version": 1, "routing_version": 1}}}})
		case "/api/node/v1/users":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{map[string]any{"id": 1, "uuid": testUUID}}})
		case "/api/node/v1/routing":
			json.MarshalWrite(w, egress.Bundle{Revision: routing.Revision(), Config: routing})
		case "/api/node/v1/probe-jobs":
			json.MarshalWrite(w, map[string]any{"items": []any{}})
		default:
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	p := NewWithContext(ctx, runtimeConfig(server.URL))
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal("managed connection did not forward", err)
	}
	defer conn.Close()
	cancel(errors.New("license expired"))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("managed egress kept forwarding after license cancellation")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("license cancellation did not terminate the managed connection")
	}
	if err := p.Close(); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
