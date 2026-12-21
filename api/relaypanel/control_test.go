package relaypanel

import (
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/gorilla/websocket"
)

func controlDigest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func TestControlDeltaIntegrity(t *testing.T) {
	for _, tc := range []struct {
		kind, before, after, patch string
		remove                     []string
	}{
		{"users", `[{"id":1},{"id":10}]`, `[{"id":2,"node_iplimit":3},{"id":10}]`, `{"2":{"id":2,"node_iplimit":3}}`, []string{"1"}},
		{"users", `[{"id":1}]`, `[]`, `{}`, []string{"1"}},
		{"info", `{"custom_config":{"port":23},"node_speedlimit":1}`, `{"custom_config":{"port":23},"node_speedlimit":9}`, `{"node_speedlimit":9}`, nil},
	} {
		a := controlAck{Type: tc.kind, Base: controlDigest(tc.before), Revision: controlDigest(tc.after), Remove: tc.remove}
		if err := json.Unmarshal([]byte(tc.patch), &a.Patch); err != nil {
			t.Fatal(err)
		}
		b := controlSnapshot{`"` + a.Base + `"`, []byte(tc.before)}
		raw, ok := b.merge(a)
		if !ok || string(raw) != `{"ok":true,"data":`+tc.after+`}` {
			t.Fatal("failed to reconstruct", tc.kind)
		}
		a.Base = strings.Repeat("f", 64)
		if _, ok = b.merge(a); ok {
			t.Fatal("stale base accepted")
		}
		a.Base = controlDigest(tc.before)
		a.Revision = strings.Repeat("0", 64)
		if _, ok = b.merge(a); ok {
			t.Fatal("incorrect digest accepted")
		}
	}
}

func TestControlSharedConnectionAndRESTRecovery(t *testing.T) {
	const initial = `[{"id":3,"node_iplimit":1,"node_speedlimit":0,"uuid":"old"}]`
	const changed = `[{"id":3,"node_iplimit":2,"node_speedlimit":3,"uuid":"next"}]`
	var users, traffic, online, status atomic.Int32
	var sockets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/node/v1/users":
			n := users.Add(1)
			data := initial
			if n > 1 {
				data = changed
			}
			if n == 2 && r.Header.Get("If-None-Match") != "" {
				t.Error("conditional resync after invalid patch")
			}
			w.Header().Set("ETag", `"`+controlDigest(data)+`"`)
			fmt.Fprint(w, `{"ok":true,"data":`+data+`}`)
		case "/api/node/v1/traffic":
			traffic.Add(1)
			fmt.Fprint(w, `{"ok":true,"batch_id":"batch"}`)
		case "/api/node/v1/online":
			online.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		case "/api/node/v1/status":
			status.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		case "/api/node/v1/events":
			sockets.Add(1)
			if r.Header.Get("X-Relay-Machine") != "7" || r.Header.Get("X-Relay-Node") != "" {
				t.Error("wrong event scope")
			}
			up := websocket.Upgrader{Subprotocols: []string{controlProtocol}}
			ws, err := up.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()
			var held *controlAck
			var previous uint64
			for {
				_, raw, err := ws.ReadMessage()
				if err != nil {
					return
				}
				var q controlRequest
				if json.Unmarshal(raw, &q) != nil || q.ID <= previous || q.Version != 1 {
					t.Error("invalid sequence")
					return
				}
				previous = q.ID
				a := controlAck{Version: 1, ID: q.ID, Node: q.Node, Type: q.Type, Base: q.Base, Status: 200}
				switch q.Type {
				case "users":
					a.Revision = controlDigest(changed)
					a.Patch = map[string]jsontext.Value{"3": []byte(changed[1 : len(changed)-1])}
					if q.Base != controlDigest(initial) {
						a.Revision = strings.Repeat("0", 64)
					}
				case "status", "online":
					if q.Node == 9 {
						return
					} // disconnect before the ACK
					if len(q.Body) == 0 {
						t.Error("missing report")
					}
					a.Body = []byte(`{"ok":true}`)
					if held == nil {
						held = &a
						continue
					}
				default:
					t.Errorf("unexpected operation %s", q.Type)
					return
				}
				send := func(ack controlAck) { msg, _ := json.Marshal(ack); ws.WriteMessage(websocket.TextMessage, msg) }
				send(a)
				if held != nil {
					send(*held)
					held = nil
				}
			}
		default:
			t.Errorf("unexpected REST call %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	machine := New(&api.Config{APIHost: srv.URL, MachineID: 7})
	machine.UseControl(new(ControlLink))
	client := func(id int) *APIClient {
		c := New(&api.Config{APIHost: srv.URL, MachineID: 7, NodeID: id})
		c.UseControl(machine.link)
		return c
	}
	c := client(1)
	if _, err := c.GetUserList(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{}, 2)
	go machine.listen(ctx, func(Hint) { ready <- struct{}{} })
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("no connection")
	}
	rows, err := c.GetUserList()
	if err != nil || len(*rows) != 1 || (*rows)[0].DeviceLimit != 2 || (*rows)[0].SpeedLimit != 375000 || users.Load() != 1 {
		t.Fatal("delta not applied", err)
	}
	if _, err = c.GetUserList(); err != nil || users.Load() != 2 {
		t.Fatal("missing full recovery", err)
	}
	c.state.mu.Lock()
	c.state.checked["/api/node/v1/users"] = time.Now().Add(-6 * time.Minute)
	c.state.mu.Unlock()
	if _, err = c.GetUserList(); err != nil || users.Load() != 3 {
		t.Fatal("missing periodic REST validation", err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := c.ReportRuntime(api.RuntimeStatus{State: "running"}); err != nil {
			t.Error(err)
		}
	})
	wg.Go(func() {
		if err := client(2).ReportNodeOnlineUsers(&[]api.OnlineUser{{UID: 3, IP: "192.0.2.1"}}); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()
	if sockets.Load() != 1 || online.Load() != 0 || status.Load() != 0 {
		t.Fatal("shared out-of-order ACKs fell back to REST")
	}
	if err := c.ReportTrafficBatch("batch", nil); err != nil || traffic.Load() != 1 {
		t.Fatal("traffic left REST", err)
	}
	if err := client(9).ReportRuntime(api.RuntimeStatus{}); err != nil || status.Load() != 1 {
		t.Fatal("lost report on disconnect", err)
	}
}

func TestControlTimeoutLeavesRESTBudget(t *testing.T) {
	var requests, retries atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/node/v1/status" {
			retries.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		up := websocket.Upgrader{Subprotocols: []string{controlProtocol}}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		for {
			if _, _, err = ws.ReadMessage(); err != nil {
				return
			}
			requests.Add(1) // Deliberately withhold the ACK.
		}
	}))
	defer srv.Close()
	machine := New(&api.Config{APIHost: srv.URL, MachineID: 7})
	machine.UseControl(new(ControlLink))
	c := New(&api.Config{APIHost: srv.URL, MachineID: 7, NodeID: 1})
	c.UseControl(machine.link)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ready := make(chan struct{}, 2)
	go machine.listen(ctx, func(Hint) { ready <- struct{}{} })
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("no connection")
	}
	for range 2 {
		budget, finish := context.WithTimeout(ctx, time.Second)
		err := c.WithContext(budget).(api.RuntimeClient).ReportRuntime(api.RuntimeStatus{})
		finish()
		if err != nil {
			t.Fatal(err)
		}
	}
	if requests.Load() != 1 || retries.Load() != 2 {
		t.Fatal("ACK timeout did not trigger REST cooldown")
	}
}
