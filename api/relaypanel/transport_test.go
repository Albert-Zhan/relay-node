package relaypanel

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestNodeRequestsShareBearerAndRejectRedirects(t *testing.T) {
	paths := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Relay-Machine") != "7" || r.Header.Get("X-Relay-Node") != "7" || r.Header.Get("Authorization") != "Bearer test-secret" || r.URL.Query().Has("key") {
			t.Error("unexpected credential transport")
		}
		if r.URL.Path != "/api/node/v1/nodes/7/info" && r.URL.Query().Get("node_id") != "7" {
			t.Error("wrong node identity")
		}
		paths[r.URL.Path]++
		if r.URL.Path == "/api/node/v1/online" {
			var body struct {
				Data []map[string]any `json:"data"`
			}
			if err := json.UnmarshalRead(r.Body, &body); err != nil || len(body.Data) != 1 || body.Data[0]["user_id"] != float64(3) || body.Data[0]["ip"] != "192.0.2.1" {
				t.Error("incorrect online payload", err)
			}
		}
		if r.URL.Path == "/redirected" {
			t.Error("followed redirect")
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c := New(&api.Config{MachineID: 7, APIHost: srv.URL, NodeID: 7, Key: "test-secret"})
	_, info := c.GetNodeInfo()
	_, users := c.GetUserList()
	_, rules := c.GetNodeRule()
	online := c.ReportNodeOnlineUsers(&[]api.OnlineUser{{UID: 3, IP: "192.0.2.1"}})
	audit := c.ReportIllegal(&[]api.DetectResult{})
	for _, err := range []error{info, users, rules, online, audit} {
		var status *api.HTTPStatusError
		if !errors.As(err, &status) || status.StatusCode != 307 {
			t.Fatal(err)
		}
	}
	srv.Close()
	if len(paths) != 5 {
		t.Fatal(paths)
	}
}

func TestOnlyExplicitSuspensionStopsNode(t *testing.T) {
	for _, tc := range []struct {
		body  string
		pause bool
	}{
		{`{"error":"HTTPS required."}`, false},
		{`{"code":"node_unavailable"}`, true},
		{`{"code":"node_unavailable"}junk`, false},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403); w.Write([]byte(tc.body)) }))
		c := New(&api.Config{MachineID: 7, APIHost: s.URL, NodeID: 1, Key: "test"})
		_, err := c.GetUserList()
		s.Close()
		var pause *api.NodeUnavailableError
		if err == nil || errors.As(err, &pause) != tc.pause {
			t.Fatal(tc, err)
		}
	}
}
