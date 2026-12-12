package panel

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
)

func TestRelayPanelNestedTransportSettingsForwardAndReport(t *testing.T) {
	for _, tc := range []struct {
		name, network, nodeType, cipher string
		keyBytes                        int
	}{
		{"vless_ws", "ws", "Vless", "", 0},
		{"vless_grpc", "grpc", "Vless", "", 0},
		{"ss2022_aes128", "tcp", "Shadowsocks", "2022-blake3-aes-128-gcm", 16},
		{"ss2022_aes256", "tcp", "Shadowsocks", "2022-blake3-aes-256-gcm", 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			network := tc.network
			port := availablePort(t)
			echo := echoServer(t)
			custom := map[string]any{"offset_port_node": port, "network": network, "allow_insecure": false, "enable_vless": tc.keyBytes == 0}
			sort := 11
			if tc.keyBytes > 0 {
				sort = 1
			}
			stream := map[string]any{"network": network}
			if network == "ws" {
				custom["ws-opts"] = map[string]any{"path": "/relaypanel-ws", "headers": map[string]string{"Host": "ws.example.test"}}
				stream["wsSettings"] = map[string]any{"path": "/relaypanel-ws", "host": "ws.example.test"}
			} else if network == "grpc" {
				custom["grpc_opts"] = map[string]any{"grpc-service-name": "relaypanel-grpc"}
				stream["grpcSettings"] = map[string]any{"serviceName": "relaypanel-grpc"}
			}
			serverKey := base64.StdEncoding.EncodeToString(make([]byte, tc.keyBytes))
			password := base64.StdEncoding.EncodeToString([]byte(testUUID[:tc.keyBytes]))
			user := map[string]any{"id": 1, "uuid": testUUID}
			if tc.keyBytes > 0 {
				custom["method"], custom["server_key"] = tc.cipher, serverKey
				user["passwd"] = password
			}
			var reported atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				var data any = []any{}
				switch r.URL.Path {
				case "/api/node/v1/nodes/1/info":
					data = map[string]any{"sort": sort, "version": "2026.11", "custom_config": custom}
				case "/api/node/v1/users":
					data = []any{user}
				case "/api/node/v1/traffic":
					var payload struct {
						BatchID string `json:"batch_id"`
						Data    []struct {
							Up   int64 `json:"u"`
							Down int64 `json:"d"`
						} `json:"data"`
					}
					if err := json.UnmarshalRead(r.Body, &payload); err != nil {
						t.Error(err)
					}
					for _, row := range payload.Data {
						reported.Add(row.Up + row.Down)
					}
					json.MarshalWrite(w, map[string]any{"ok": true, "batch_id": payload.BatchID})
					return

				}
				json.MarshalWrite(w, map[string]any{"ok": true, "data": data})
			}))
			defer server.Close()
			cfg := runtimeConfig(server.URL)
			p := New(cfg)
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			out := map[string]any{
				"protocol": "vless", "streamSettings": stream, "settings": map[string]any{"vnext": []any{map[string]any{
					"address": "127.0.0.1", "port": port, "users": []any{map[string]any{"id": testUUID, "encryption": "none"}},
				}}},
			}
			if tc.keyBytes > 0 {
				out["protocol"] = "shadowsocks"
				out["settings"] = map[string]any{"servers": []any{map[string]any{"address": "127.0.0.1", "port": port,
					"method": tc.cipher, "password": serverKey + ":" + password}}}
			}
			raw, err := json.Marshal(map[string]any{"outbounds": []any{out}})
			if err != nil {
				t.Fatal(err)
			}
			var cc conf.Config
			if err := json.Unmarshal(raw, &cc); err != nil {
				t.Fatal(err)
			}
			built, err := cc.Build()
			if err != nil {
				t.Fatal(err)
			}
			client, err := core.New(built)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if err := client.Start(); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			addr := echo.Addr().(*net.TCPAddr)
			conn, err := core.Dial(ctx, client, xnet.TCPDestination(xnet.IPAddress(addr.IP), xnet.Port(addr.Port)))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			if _, err := io.WriteString(conn, "ping"); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, 4)
			if _, err := io.ReadFull(conn, got); err != nil || string(got) != "ping" {
				t.Fatalf("forwarding failed: %v", err)
			}
			conn.Close()
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}
			if reported.Load() < 8 {
				t.Fatal("RelayPanel traffic report did not include proxy traffic")
			}
		})
	}
}
