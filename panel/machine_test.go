package panel

import (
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

	"github.com/gorilla/websocket"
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
	cfg.Machine = cfg.NodesConfig[0]
	cfg.NodesConfig = nil
	cfg.Machine.ApiConfig.NodeID = 0
	cfg.Machine.ApiConfig.MachineID = 7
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
		time.Sleep(100 * time.Millisecond)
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
	f := FileConfig{Connection: Connection{APIHost: s.URL}, MachineID: 1, MachineToken: strings.Repeat("b", 64), Backend: &BackendConfig{}}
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
	f.NodeID = 2
	if _, err = f.RuntimeConfig(t.TempDir()); err == nil {
		t.Fatal("accepted mixed mode")
	}
}
