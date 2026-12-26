package panel

import (
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// Bind the replacement listener to an occupied loopback port. Each rollback
// must retain a working listener without resurrecting the revoked generation.
func TestListenerRollbackKeepsRevocations(t *testing.T) {
	port := availablePort(t)
	echo := echoServer(t)
	target := echo.Addr().(*net.TCPAddr).Port
	var revoked atomic.Bool
	var polls atomic.Int32
	server, state := panelAPI(t, port)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/node/v1/users" && revoked.Load() {
			polls.Add(1)
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
			return
		}
		server.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	cfg := fixtureConfig(t, srv)
	cfg.Machine.ControllerConfig.UpdatePeriodic = 1
	cfg.StateDir = t.TempDir()
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	client, err := dialVLESS(t, port, target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	state.port.Store(int32(target))
	revoked.Store(true)
	eventually(t, func() bool { return polls.Load() >= 2 })
	client.SetDeadline(time.Now().Add(time.Second))
	if _, err = client.Write([]byte("ping")); err == nil {
		if _, err = client.Read(make([]byte, 4)); err == nil {
			t.Fatal("revoked session forwarded traffic")
		}
	}
	eventually(t, func() bool {
		probe, e := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
		if e != nil {
			return false
		}
		probe.Close()
		return true
	})
	if c, err := dialVLESS(t, port, target); err == nil {
		c.Close()
		t.Fatal("listener rollback restored revoked credential")
	}
}

func TestMissingTunnelKeepsActiveVLESSStream(t *testing.T) {
	const missing = "fd00:1234:5678::abcd"
	if probe, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.ParseIP(missing)}); err == nil {
		probe.Close()
		t.Skip("host permits binding the test address")
	}
	echo := echoServer(t)
	server, state := panelAPI(t, 0)
	cfg := fixtureConfig(t, server)
	cfg.Machine.ControllerConfig.UpdatePeriodic = 1
	p, port := startTestListener(t, cfg, state)
	defer p.Close()
	client, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	state.overrides.Store(map[string]any{"extensions": map[string]any{"relay_node": map[string]any{
		"version": 1, "listen_ip_version": 2, "listen_ipv6": missing,
	}}})
	// Three more user fetches guarantee that at least one complete poll saw
	// the new configuration, even if another poll was already in flight.
	before := state.userRequests.Load()
	eventually(t, func() bool { return state.userRequests.Load() >= before+3 })
	client.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := client.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(client, buf); err != nil || string(buf) != "ping" {
		t.Fatal("lost existing stream during tunnel retry", err)
	}
}
