package panel

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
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
	"testing"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/app/mydispatcher"
	"github.com/XrayR-project/XrayR/service/controller"
)

const testUUID = "11111111-1111-4111-8111-111111111111"

type mockState struct {
	port              atomic.Int32
	userRequests      atomic.Int32
	breakAfterPrepare atomic.Bool
	broken            atomic.Bool
	vision            atomic.Bool
	overrides         atomic.Value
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
		if state.broken.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/api/v1/server/UniProxy/config":
			payload := map[string]any{"server_port": state.port.Load(), "network": "tcp", "tls": 0, "routes": []any{}}
			for key, value := range state.overrides.Load().(map[string]any) {
				payload[key] = value
			}
			if state.vision.Load() {
				payload["flow"] = "xtls-rprx-vision"
			}
			json.NewEncoder(w).Encode(payload)
		case "/api/v1/server/UniProxy/user":
			json.NewEncoder(w).Encode(map[string]any{"users": []any{map[string]any{"id": 1, "uuid": testUUID}}})
			n := state.userRequests.Add(1)
			if n == 2 && state.breakAfterPrepare.Load() {
				state.broken.Store(true)
			}
		case "/api/v1/server/UniProxy/push":
			var payload map[int][]int64
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			state.mu.Lock()
			for id, values := range payload {
				state.reports = append(state.reports, api.UserTraffic{UID: id, Upload: values[0], Download: values[1]})
			}
			state.mu.Unlock()
			w.Write([]byte("{}"))
		default:
			w.WriteHeader(404)
		}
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

func runtimeConfig(host string) *Config {
	return &Config{NodesConfig: []*NodesConfig{{
		PanelType: "NewV2board", ApiConfig: &api.Config{APIHost: host, NodeID: 1, NodeType: "Vless", Key: "test", DeviceLimit: 1},
		ControllerConfig: &controller.Config{AllowPrivateIP: true, ListenIP: "127.0.0.1", SendIP: "0.0.0.0", UpdatePeriodic: 3600, DisableSniffing: true},
	}}}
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
	cfg := runtimeConfig(server.URL)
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
	tag := p.Service[0].(*controller.Controller).Tag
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
	p := New(runtimeConfig(server.URL))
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
	if err := p.Reload(runtimeConfig(server.URL)); err == nil {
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
	p := New(runtimeConfig(server.URL))
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	invalid := runtimeConfig(server.URL)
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
