package panel

import (
	"encoding/json/v2"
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
	cfg := runtimeConfig(srv.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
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
