package panel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/xtls/xray-core/common/geodata"
	"google.golang.org/protobuf/proto"
)

func TestManagedRoutingColdStartIsolationRecoveryAndReload(t *testing.T) {
	for _, failure := range []string{"missing-file", "missing-category", "fetch-failure", "activation-failure"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("XRAY_LOCATION_ASSET", root)
			data, err := proto.Marshal(&geodata.GeoSiteList{Entry: []*geodata.GeoSite{{Code: "NETFLIX", Domain: []*geodata.Domain{{Type: geodata.Domain_Domain, Value: "example.com"}}}}})
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			asset := &egress.Asset{SHA256: hex.EncodeToString(sum[:])}
			good := egress.Config{Version: 1, Enabled: true, FailurePolicy: "block", Outbounds: []egress.Outbound{}, Rules: []egress.Rule{{MatchType: "geosite", Value: "netflix", Network: "tcp,udp"}}, Geosite: asset}
			bad := good.Clone()
			if failure == "missing-category" {
				bad.Rules[0].Value = "absent-category"
			}
			if failure != "missing-file" {
				if err := os.WriteFile(filepath.Join(root, "geosite.dat"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			port, other := availablePort(t), availablePort(t)
			var repaired, reloadBroken, disabled atomic.Bool
			var userEnabled atomic.Bool
			userEnabled.Store(true)
			repaired.Store(failure == "activation-failure")
			var mu sync.Mutex
			statuses := map[string]api.RuntimeStatus{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				key := r.Header.Get("Authorization")
				switch r.URL.Path {
				case "/api/node/v1/nodes/1/info", "/api/node/v1/nodes/2/info":
					if disabled.Load() && strings.Contains(r.URL.Path, "/1/") {
						w.WriteHeader(http.StatusForbidden)
						json.MarshalWrite(w, map[string]any{"code": "node_unavailable"})
						return
					}
					listen := port
					if strings.Contains(r.URL.Path, "/2/") {
						listen = other
					}
					json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{"sort": 11, "custom_config": map[string]any{"offset_port_node": listen, "network": "tcp", "enable_vless": true}, "extensions": map[string]any{"relay_node": map[string]any{"version": 1, "routing_version": 1, "status_version": 1}}}})
				case "/api/node/v1/users":
					users := []any{map[string]any{"id": 1, "uuid": testUUID}}
					if r.URL.Query().Get("node_id") == "1" && !userEnabled.Load() {
						users = []any{}
					}
					json.MarshalWrite(w, map[string]any{"ok": true, "data": users})
				case "/api/node/v1/routing":
					cfg := egress.Config{Version: egress.Version, FailurePolicy: "block", Outbounds: []egress.Outbound{}, Rules: []egress.Rule{}}
					if key == "Bearer test" {
						if reloadBroken.Load() {
							cfg = good.Clone()
							cfg.Geosite.SHA256 = strings.Repeat("f", 64)
						} else if !repaired.Load() {
							if failure == "fetch-failure" {
								w.WriteHeader(503)
								return
							}
							cfg = bad
						} else {
							cfg = good
						}
					}
					json.MarshalWrite(w, egress.Bundle{Revision: cfg.Revision(), Config: cfg})
				case "/api/node/v1/status":
					var s api.RuntimeStatus
					if err := json.UnmarshalRead(r.Body, &s); err != nil {
						t.Error(err)
					}
					mu.Lock()
					statuses[key] = s
					mu.Unlock()
					json.MarshalWrite(w, map[string]any{"ok": true})
				case "/api/node/v1/probe-jobs":
					json.MarshalWrite(w, map[string]any{"items": []any{}})
				default:
					json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
				}
			}))
			defer server.Close()
			cfg := runtimeConfig(server.URL)
			cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
			second := runtimeConfig(server.URL).NodesConfig[0]
			second.ApiConfig.NodeID, second.ApiConfig.Key = 2, "other"
			second.ControllerConfig.UpdatePeriodic = 1
			cfg.NodesConfig = append(cfg.NodesConfig, second)
			p := New(cfg)
			if failure == "activation-failure" {
				if err := p.Prepare(); err != nil {
					t.Fatal(err)
				}
				// Simulate a resource disappearing after validation but before the
				// process activates any listeners.
				if err := os.Remove(filepath.Join(root, "geosite.dat")); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(root, "egress-assets", asset.SHA256+".dat")); err != nil {
					t.Fatal(err)
				}
			}
			if err := p.Start(); err != nil {
				t.Fatal("one routing failure blocked the whole process", err)
			}
			defer p.Close()
			assertClosed := func() {
				t.Helper()
				if conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second); err == nil {
					conn.Close()
					t.Fatal("unvalidated routing silently opened a listener")
				}
			}
			assertClosed()
			eventually(t, func() bool {
				mu.Lock()
				defer mu.Unlock()
				s := statuses["Bearer test"]
				return s.RoutingVersion == 1 && !s.ListenerReady && s.RoutingError != "" && s.AppliedRoutingRevision == ""
			})
			echo := echoServer(t)
			conn, err := dialVLESS(t, other, echo.Addr().(*net.TCPAddr).Port)
			if err != nil {
				t.Fatal("healthy sibling node could not forward", err)
			}
			defer conn.Close()
			// A panel denial must continue to dominate routing recovery.
			disabled.Store(true)
			eventually(t, func() bool {
				mu.Lock()
				defer mu.Unlock()
				return statuses["Bearer test"].State == "suspended"
			})
			if err := os.WriteFile(filepath.Join(root, "geosite.dat"), data, 0600); err != nil {
				t.Fatal(err)
			}
			repaired.Store(true)
			if failure == "activation-failure" {
				userEnabled.Store(false)
			}
			assertClosed()
			disabled.Store(false)
			eventually(t, func() bool {
				mu.Lock()
				defer mu.Unlock()
				s := statuses["Bearer test"]
				return s.ListenerReady && s.RoutingError == "" && s.AppliedRoutingRevision == good.Revision()
			})
			if failure == "activation-failure" {
				if revoked, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port); err == nil {
					revoked.Close()
					t.Fatal("recovery reused a revoked startup credential")
				}
				userEnabled.Store(true)
			}
			eventually(t, func() bool {
				recovered, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
				if err != nil {
					return false
				}
				recovered.Close()
				return true
			})
			if recovered, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port); err != nil {
				t.Fatal("repaired routing did not recover the listener", err)
			} else {
				recovered.Close()
			}
			reloadBroken.Store(true)
			if err := p.Reload(cfg); err == nil {
				t.Fatal("invalid routing replaced the running instance during reload")
			}
			conn.SetDeadline(time.Now().Add(time.Second))
			if _, err := io.WriteString(conn, "live"); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(conn, make([]byte, 4)); err != nil {
				t.Fatal("rejected reload interrupted an existing connection", err)
			}
		})
	}
}
