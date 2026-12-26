package panel

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/service/controller"
)

const testUUID = "11111111-1111-4111-8111-111111111111"

type mockState struct {
	bundle            atomic.Pointer[api.CertificateBundle]
	port              atomic.Int32
	userRequests      atomic.Int32
	nodeKbps          atomic.Int32
	userKbps          atomic.Int32
	breakAfterPrepare atomic.Bool
	broken            atomic.Bool
	disabled          atomic.Bool
	requests          atomic.Int32
	vision            atomic.Bool
	overrides         atomic.Value
	rulePattern       atomic.Pointer[string]
	mu                sync.Mutex
	reports           []api.UserTraffic
}

func panelAPI(t *testing.T, port int) (*httptest.Server, *mockState) {
	t.Helper()
	state := new(mockState)
	state.port.Store(int32(port))
	state.overrides.Store(map[string]any{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		state.requests.Add(1)
		if state.disabled.Load() && (r.URL.Path == "/api/node/v1/nodes/1/info" || r.URL.Path == "/api/node/v1/users") {
			w.WriteHeader(http.StatusForbidden)
			json.MarshalWrite(w, map[string]any{"code": "node_unavailable"})
			return
		}
		if state.broken.Load() {
			w.WriteHeader(503)
			return
		}
		var data any = []any{}
		switch r.URL.Path {
		case "/api/node/v1/nodes/1/info":
			custom := map[string]any{"offset_port_node": state.port.Load(), "network": "tcp", "enable_vless": true}
			sort := 11
			for key, value := range state.overrides.Load().(map[string]any) {
				if key == "sort" {
					sort = value.(int)
				} else if key == "cipher" {
					custom["method"] = value
				} else {
					custom[key] = value
				}
			}
			if state.vision.Load() {
				custom["flow"] = "xtls-rprx-vision"
			}
			data = map[string]any{"node_speedlimit": float64(state.nodeKbps.Load()) / 1000, "sort": sort, "type": "arbitrary-panel-name", "version": "2026.11", "custom_config": custom}
			if state.bundle.Load() != nil {
				custom["host"] = "example.com"
				data.(map[string]any)["extensions"] = map[string]any{"relay_node": map[string]any{"version": 1, "certificate": api.CertificateReference{ID: 1, Revision: 1, Source: "panel", ServerName: "example.com"}}}
			}
			if ext, ok := custom["extensions"]; ok {
				data.(map[string]any)["extensions"] = ext
				delete(custom, "extensions")
			}
		case "/api/node/v1/certificate":
			json.MarshalWrite(w, state.bundle.Load())
			return
		case "/api/node/v1/certificate/status":
			json.MarshalWrite(w, map[string]bool{"ok": true})
			return
		case "/api/node/v1/users":
			user := map[string]any{"id": 1, "uuid": testUUID, "node_iplimit": 1, "node_speedlimit": float64(state.userKbps.Load()) / 1000}
			overrides := state.overrides.Load().(map[string]any)
			if overrides["sort"] == 1 {
				length := 16
				if overrides["cipher"] == "2022-blake3-aes-256-gcm" {
					length = 32
				}
				user["passwd"] = base64.StdEncoding.EncodeToString([]byte(testUUID[:length]))
			}
			data = []any{user}
			n := state.userRequests.Add(1)
			if n == 2 && state.breakAfterPrepare.Load() {
				state.broken.Store(true)
			}
		case "/api/node/v1/traffic":
			var payload struct {
				BatchID string             `json:"batch_id"`
				Data    []map[string]int64 `json:"data"`
			}
			if err := json.UnmarshalRead(r.Body, &payload); err != nil {
				t.Error(err)
			}
			state.mu.Lock()
			for _, row := range payload.Data {
				state.reports = append(state.reports, api.UserTraffic{UID: int(row["user_id"]), Upload: row["u"], Download: row["d"]})
			}
			state.mu.Unlock()

			json.MarshalWrite(w, map[string]any{"ok": true, "batch_id": payload.BatchID})
			return
		case "/api/node/v1/rules":
			if pattern := state.rulePattern.Load(); pattern != nil {
				data = []any{map[string]any{"id": 7, "match_type": "regex", "value": *pattern, "action": "block"}}
			}
		case "/api/node/v1/online", "/api/node/v1/audit":
		default:
			w.WriteHeader(404)
			return
		}
		json.MarshalWrite(w, map[string]any{"ok": true, "data": data})
	}))
	t.Cleanup(server.Close)
	return server, state
}

func availablePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

const testMachineToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// Allocate the service port after creating all HTTP fixtures. Explicit
// preparation makes a bind failure visible instead of retrying in the supervisor.
func startTestListener(t *testing.T, cfg *Config, state *mockState) (*Panel, int) {
	t.Helper()
	for attempt := 1; ; attempt++ {
		port := availablePort(t)
		state.port.Store(int32(port))
		p := New(cfg)
		if err := p.Prepare(); err != nil {
			t.Fatal(err)
		}
		err := p.Start()
		if err == nil {
			return p, port
		}
		p.Close()
		if attempt >= 3 || !errors.Is(err, syscall.EADDRINUSE) {
			t.Fatal(err)
		}
	}
}

func runtimeConfig(host string) *Config {
	return &Config{Machine: &NodeConfig{
		ApiConfig:        &api.Config{APIHost: host, MachineID: 7, Key: testMachineToken},
		ControllerConfig: &controller.Config{AllowPrivateIP: true, ListenIP: "127.0.0.1", SendIP: "0.0.0.0", UpdatePeriodic: 3600, DisableSniffing: true},
	}}
}

// Exercise discovery and real scoped requests even for single-node fixtures.
// A repeated server handles both IDs. Separate fixtures each expose node 1.
func fixtureConfig(t *testing.T, nodes ...*httptest.Server) *Config {
	t.Helper()
	ids := make([]int, len(nodes))
	for i := range ids {
		ids[i] = i + 1
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testMachineToken || r.Header.Get("X-Relay-Machine") != "7" {
			t.Error("missing machine credentials")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/api/node/v1/events" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/api/node/v1/machine" {
			json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{"machine_id": 7, "node_ids": ids, "limits": api.ConnectionLimits{}}})
			return
		}
		id, err := strconv.Atoi(r.Header.Get("X-Relay-Node"))
		if err != nil || id < 1 || id > len(nodes) {
			t.Error("missing assigned node")
			w.WriteHeader(403)
			return
		}
		target := nodes[id-1]
		if target != nodes[0] && r.URL.Path == "/api/node/v1/nodes/"+strconv.Itoa(id)+"/info" {
			r.URL.Path = "/api/node/v1/nodes/1/info"
		}
		target.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	cfg := runtimeConfig(server.URL)
	cfg.StateDir = t.TempDir()
	cfg.WebSocket = new(bool)
	return cfg
}

func echoServer(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var connections []net.Conn
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			connections = append(connections, c)
			mu.Unlock()
			wg.Add(1)
			go func() { defer wg.Done(); defer c.Close(); io.Copy(c, c) }()
		}
	}()
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		for _, c := range connections {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return l
}

func dialVLESS(t *testing.T, port, target int) (net.Conn, error) {
	t.Helper()
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	id, _ := hex.DecodeString("11111111111141118111111111111111")
	header := append([]byte{0}, id...)
	header = append(header, 0, 1)
	header = binary.BigEndian.AppendUint16(header, uint16(target))
	header = append(header, 1, 127, 0, 0, 1)
	if _, err = c.Write(append(header, []byte("ping")...)); err != nil {
		c.Close()
		return nil, err
	}
	response := make([]byte, 6)
	if _, err = io.ReadFull(c, response); err != nil {
		c.Close()
		return nil, err
	}
	if string(response[2:]) != "ping" {
		t.Fatalf("invalid echo: %q", response)
	}
	return c, nil
}

func TestRealVLESSCustomRoutePoliciesAndStats(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	cfg := fixtureConfig(t, server)
	dir := t.TempDir()
	cfg.OutboundConfigPath = filepath.Join(dir, "outbound.json")
	cfg.RouteConfigPath = filepath.Join(dir, "route.json")
	if err := os.WriteFile(cfg.OutboundConfigPath, []byte(`[{"tag":"custom","protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1/32"]}]}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.RouteConfigPath, []byte(`{"rules":[{"type":"field","network":"tcp","outboundTag":"custom"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	target := echo.Addr().(*net.TCPAddr).Port
	conn, err := dialVLESS(t, port, target)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	tag := p.controllers[0].Tag
	for i := 0; i < 2; i++ {
		users, err := manager.Limiter.GetOnlineDevice(tag)
		if err != nil || len(*users) != 1 || (*users)[0].UID != 1 {
			t.Fatalf("policy chain not reached: %v %v", users, err)
		}
	}
	if err := manager.RuleManager.UpdateRule(tag, []api.DetectRule{{ID: 7, Pattern: regexp.MustCompile("127\\.0\\.0\\.1")}}); err != nil {
		t.Fatal(err)
	}
	if blocked, err := dialVLESS(t, port, target); err == nil {
		blocked.Close()
		t.Fatal("node rule did not block custom outbound route")
	}
	results, _ := manager.RuleManager.GetDetectResult(tag)
	if len(*results) != 1 || (*results)[0].RuleID != 7 {
		t.Fatal(results)
	}
	if err := manager.RuleManager.UpdateRule(tag, nil); err != nil {
		t.Fatal(err)
	}
	// Close must terminate the still-active first connection and report its bytes.
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	var up, down int64
	for _, r := range state.reports {
		up += r.Upload
		down += r.Download
	}
	if up < 4 || down != 4 {
		t.Fatalf("traffic: up=%d down=%d", up, down)
	}
}

func TestReloadActivationFailureRestoresCachedNode(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	p := New(fixtureConfig(t, server))
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	state.port.Store(int32(occupied.Addr().(*net.TCPAddr).Port))
	state.breakAfterPrepare.Store(true)
	candidate := fixtureConfig(t, server)
	candidate.StateDir = p.panelConfig.StateDir
	if err := p.Reload(candidate); err == nil {
		t.Fatal("activation conflict was accepted")
	}
	if !p.Running {
		t.Fatal("previous instance was not restored")
	}
	if state.userRequests.Load() != 2 {
		t.Fatal("rollback unexpectedly fetched panel state")
	}
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatalf("restored node: %v", err)
	}
	conn.Close()
}

func TestReloadValidationFailureKeepsListener(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, _ := panelAPI(t, port)
	p := New(fixtureConfig(t, server))
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	invalid := fixtureConfig(t, server)
	invalid.DnsConfigPath = filepath.Join(t.TempDir(), "missing")
	if err := p.Reload(invalid); err == nil {
		t.Fatal("invalid config accepted")
	}
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
