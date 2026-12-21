package panel

import (
	"crypto/x509"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	anytls "github.com/anytls/sing-anytls"
	"github.com/gorilla/websocket"
	M "github.com/sagernet/sing/common/metadata"
)

func TestMachinePushReconcileAndRevoke(t *testing.T) {
	port := availablePort(t)
	base, _ := panelAPI(t, port)
	var generation atomic.Int32
	push := make(chan struct{}, 1)
	quit := make(chan struct{})
	connected := make(chan struct{}, 1)
	token := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-Relay-Machine") != "7" || r.URL.RawQuery == token {
			t.Error("invalid credentials")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/node/v1/events":
			u := websocket.Upgrader{}
			ws, err := u.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()
			select {
			case connected <- struct{}{}:
			default:
			}
			for {
				select {
				case <-quit:
					return
				case <-push:
					if ws.WriteMessage(websocket.TextMessage, []byte("refresh")) != nil {
						return
					}
				}
			}
		case "/api/node/v1/machine":
			ids := []int{}
			switch generation.Load() {
			case 1:
				ids = []int{1}
			case 2:
				ids = []int{1, 2}
			case 3:
				w.WriteHeader(503)
				return
			case 4:
				w.WriteHeader(403)
				fmt.Fprint(w, `{"code":"machine_unavailable"}`)
				return
			}
			json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{"machine_id": 7, "node_ids": ids, "limits": map[string]int{"max_user_connections": 1}}})
		default:
			if r.Header.Get("X-Relay-Node") == "2" {
				w.WriteHeader(503)
				return
			}
			if r.Header.Get("X-Relay-Node") != "1" {
				t.Error("missing scoped ID")
			}
			base.Config.Handler.ServeHTTP(w, r)
		}
	}))
	defer server.Close()
	defer close(quit)
	cfg := runtimeConfig(server.URL)
	cfg.StateDir = t.TempDir()
	cfg.Machine.ApiConfig.Key = token
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("no event channel")
	}
	trigger := func(v int32) { generation.Store(v); push <- struct{}{} }
	trigger(1)
	echo := echoServer(t)
	var conn net.Conn
	eventually(t, func() bool {
		var err error
		conn, err = dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
		return err == nil
	})
	defer conn.Close()
	if second, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port); err == nil {
		second.Close()
		t.Fatal("second connection exceeded the assigned user limit")
	}
	for _, v := range []int32{2, 3} {
		trigger(v)
		if v == 2 {
			eventually(t, func() bool { r, n := p.ListenerCounts(); return r == 1 && n == 2 })
		} else {
			time.Sleep(100 * time.Millisecond)
		}
		conn.SetDeadline(time.Now().Add(time.Second))
		_, err := conn.Write([]byte("ok"))
		if err != nil {
			t.Fatal(err)
		}
		var buf [2]byte
		if _, err = io.ReadFull(conn, buf[:]); err != nil || string(buf[:]) != "ok" {
			t.Fatal("sibling interrupted", err)
		}
	}
	trigger(4)
	eventually(t, func() bool { r, n := p.ListenerCounts(); return r == 0 && n == -1 })
	eventually(t, func() bool {
		c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), time.Millisecond*100)
		if err != nil {
			return true
		}
		c.Close()
		return false
	})
	trigger(1)
	eventually(t, func() bool {
		c, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
		if err != nil {
			return false
		}
		c.Close()
		return true
	})
}
func TestMachinePollWithoutWebSocket(t *testing.T) {
	base, _ := panelAPI(t, availablePort(t))
	var polls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/node/v1/events" {
			w.WriteHeader(404)
			return
		}
		if r.URL.Path == "/api/node/v1/machine" {
			polls.Add(1)
			fmt.Fprint(w, `{"ok":true,"data":{"machine_id":1,"node_ids":[],"limits":{}}}`)
			return
		}
		base.Config.Handler.ServeHTTP(w, r)
	}))
	defer s.Close()
	f := FileConfig{APIHost: s.URL, MachineID: 1, MachineToken: strings.Repeat("b", 64), Backend: &BackendConfig{}}
	f.Backend.Controller.UpdatePeriodic = 1
	cfg, err := f.RuntimeConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := New(cfg)
	if err = p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	eventually(t, func() bool { return polls.Load() >= 2 })
	f.MachineID = 0
	if _, err = f.RuntimeConfig(t.TempDir()); err == nil {
		t.Fatal("accepted zero machine ID")
	}
}

func TestStopAllListenersBeforeSlowTrafficFlush(t *testing.T) {
	first, second := availablePort(t), availablePort(t)
	for second == first {
		second = availablePort(t)
	}
	a, _ := panelAPI(t, first)
	b, _ := panelAPI(t, second)
	block := make(chan struct{}, 1)
	flushing := make(chan struct{}, 1)
	var slow atomic.Bool
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/node/v1/machine":
			fmt.Fprint(w, `{"ok":true,"data":{"machine_id":7,"node_ids":[1,2],"limits":{}}}`)
			return
		case "/api/node/v1/traffic":
			if slow.Load() && r.Header.Get("X-Relay-Node") == "1" {
				select {
				case flushing <- struct{}{}:
				default:
				}
				select {
				case <-block:
				case <-r.Context().Done():
					return
				}
			}
		}
		if r.Header.Get("X-Relay-Node") == "2" {
			r.URL.Path = strings.Replace(r.URL.Path, "/nodes/2/", "/nodes/1/", 1)
			b.Config.Handler.ServeHTTP(w, r)
		} else {
			a.Config.Handler.ServeHTTP(w, r)
		}
	}))
	defer s.Close()
	defer close(block)
	cfg := runtimeConfig(s.URL)
	cfg.StateDir = t.TempDir()
	cfg.Machine.ApiConfig.Key = strings.Repeat("e", 64)
	cfg.WebSocket = new(bool)
	cfg.StateDir = t.TempDir()
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if ready, n := p.ListenerCounts(); ready != 2 || n != 2 {
		t.Fatalf("listeners %d/%d", ready, n)
	}
	echo := echoServer(t)
	conn, err := dialVLESS(t, first, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	slow.Store(true)
	done := make(chan error, 1)
	go func() { done <- p.Close() }()
	select {
	case <-flushing:
	case <-time.After(4 * time.Second):
		t.Fatal("missing final traffic")
	}
	if other, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(second), time.Second); err == nil {
		other.Close()
		t.Fatal("sibling listener still open during final network flush")
	}
	block <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestCloseCancelsJoiningNode(t *testing.T) {
	blocked := make(chan struct{}, 1)
	var polls atomic.Int32
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/node/v1/machine" {
			ids := "[]"
			if polls.Add(1) > 1 {
				ids = "[5]"
			}
			fmt.Fprintf(w, `{"ok":true,"data":{"machine_id":7,"node_ids":%s,"limits":{}}}`, ids)
			return
		}
		select {
		case blocked <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer s.Close()
	defer close(release)
	f := FileConfig{APIHost: s.URL, MachineID: 7, MachineToken: strings.Repeat("b", 64), Backend: &BackendConfig{}}
	f.WebSocket = new(bool)
	f.Backend.Controller.UpdatePeriodic = 1
	f.Backend.RequestTimeout = 20
	cfg, err := f.RuntimeConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p := New(cfg)
	if err = p.Start(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-blocked:
	case <-time.After(4 * time.Second):
		t.Fatal("no assignment fetch")
	}
	done := make(chan error, 1)
	go func() { done <- p.Close() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("join blocked shutdown")
	}
}

func TestMachineVLESSAndAnyTLSShareUserCap(t *testing.T) {
	first, second := availablePort(t), availablePort(t)
	for first == second {
		second = availablePort(t)
	}
	a, _ := panelAPI(t, first)
	b, state := panelAPI(t, second)
	state.overrides.Store(map[string]any{"sort": 18, "enable_vless": false, "network": "tcp", "security": "tls"})
	roots := x509.NewCertPool()
	roots.AddCert(serveTestCertificate(t, state))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/node/v1/machine" {
			fmt.Fprint(w, `{"ok":true,"data":{"machine_id":7,"node_ids":[1,2],"limits":{"max_user_connections":1}}}`)
			return
		}
		if r.Header.Get("X-Relay-Node") == "2" {
			r.URL.Path = strings.Replace(r.URL.Path, "/nodes/2/", "/nodes/1/", 1)
			b.Config.Handler.ServeHTTP(w, r)
		} else {
			a.Config.Handler.ServeHTTP(w, r)
		}
	}))
	defer server.Close()
	cfg := runtimeConfig(server.URL)
	cfg.StateDir = t.TempDir()
	cfg.WebSocket = new(bool)
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	echo := echoServer(t)
	target := echo.Addr().(*net.TCPAddr).Port
	client := func() *anytls.Client { return anyTLSClient(t, second, roots, testUUID, nil, new(atomic.Int32)) }
	vless, err := dialVLESS(t, first, target)
	if err != nil {
		t.Fatal(err)
	}
	expectAnyTLSRejected(t, client(), M.SocksaddrFromNet(echo.Addr()))
	vless.Close()
	d := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	tag := p.controllers[0].Tag
	eventually(t, func() bool {
		return !d.Limiter.HasActiveUser(tag, api.UserTag(tag, api.UserInfo{UID: 1, UUID: testUUID}))
	})
	live := anyTLSRoundTrip(t, client(), M.SocksaddrFromNet(echo.Addr()), []byte("shared"))
	defer live.Close()
	if extra, err := dialVLESS(t, first, target); err == nil {
		extra.Close()
		t.Fatal("VLESS ignored active AnyTLS connection")
	}
	d.SetLimits(api.ConnectionLimits{MaxUserConnections: 2})
	other, err := dialVLESS(t, first, target)
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
}

func TestMachineSourceDenialAndLiveReload(t *testing.T) {
	a, b := availablePort(t), availablePort(t)
	for a == b {
		b = availablePort(t)
	}
	left, _ := panelAPI(t, a)
	right, _ := panelAPI(t, b)
	var denied atomic.Bool
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if denied.Load() && r.URL.Path == "/api/node/v1/nodes/1/info" {
			w.WriteHeader(401)
			return
		}
		left.Config.Handler.ServeHTTP(w, r)
	}))
	defer first.Close()
	cfg := fixtureConfig(t, first, right)
	cfg.Machine.ControllerConfig.UpdatePeriodic = 1
	cfg.StateDir = t.TempDir()
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	target := echoServer(t).Addr().(*net.TCPAddr).Port
	conn, err := dialVLESS(t, b, target)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	denied.Store(true)
	eventually(t, func() bool { n, want := p.ListenerCounts(); return n == 1 && want == 2 })
	if c, err := dialVLESS(t, a, target); err == nil {
		c.Close()
		t.Fatal("accepted cached authorization")
	}
	old := p.Server
	cfg.TrafficQueueLimitMiB = 32
	cfg.AuditQueueLimitMiB = 16
	for _, enabled := range []bool{true, false} {
		cfg.WebSocket = &enabled
		if err = p.Reload(cfg); err != nil {
			t.Fatal(err)
		}
		if p.Server != old || (p.stopPush != nil) != enabled {
			t.Fatal("unexpected restart or socket state")
		}
	}
	denied.Store(false)
	eventually(t, func() bool { n, want := p.ListenerCounts(); return n == 2 && want == 2 })
	conn.SetDeadline(time.Now().Add(time.Second))
	if _, err = conn.Write([]byte("live")); err != nil {
		t.Fatal(err)
	}
	var out [4]byte
	if _, err = io.ReadFull(conn, out[:]); err != nil || string(out[:]) != "live" {
		t.Fatal("sibling lost", err)
	}
}
