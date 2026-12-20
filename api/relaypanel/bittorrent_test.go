package relaypanel

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestAuditV2NegotiationClearsV1ETagAndReportsReason(t *testing.T) {
	var version atomic.Int64
	var blockOld atomic.Bool
	started, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/node/v1/nodes/7/info":
			fmt.Fprintf(w, `{"ok":true,"data":{"sort":11,"custom_config":{"offset_port_node":8443},"extensions":{"relay_node":{"version":1,"audit_rules_version":%d}}}}`, version.Load())
		case "/api/node/v1/rules":
			if r.URL.Query().Get("audit_version") == "1" {
				if blockOld.Load() {
					close(started)
					<-release
				}
				if r.URL.Query().Get("audit_version") != "1" {
					t.Error("old panel did not receive v1 request")
				}
				w.Header().Set("ETag", `"v1"`)
				fmt.Fprint(w, `{"ok":true,"data":[]}`)
			} else {
				if r.URL.Query().Get("audit_version") != "2" || r.Header.Get("If-None-Match") != "" {
					t.Error("v2 negotiation retained the v1 request/cache")
				}
				fmt.Fprint(w, `{"ok":true,"data":[{"id":1,"match_type":"protocol","value":"bittorrent","action":"block"}]}`)
			}
		case "/api/node/v1/audit":
			var body struct {
				Data []IllegalItem `json:"data"`
			}
			if err := json.UnmarshalRead(r.Body, &body); err != nil || len(body.Data) != 1 || body.Data[0].MatchReason != "public_tracker" {
				t.Error("match reason missing", err)
			}
			fmt.Fprint(w, `{"ok":true,"data":null}`)
		default:
			t.Error("unexpected path", r.URL.Path)
		}
	}))
	defer server.Close()
	c := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 7})
	if _, err := c.GetNodeInfo(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetNodeRule(); err != nil {
		t.Fatal(err)
	}
	blockOld.Store(true)
	oldDone := make(chan error, 1)
	go func() { _, err := c.GetNodeRule(); oldDone <- err }()
	<-started
	version.Store(2)
	if _, err := c.GetNodeInfo(); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-oldDone; err != nil {
		t.Fatal(err)
	}
	rules, err := c.GetNodeRule()
	if err != nil || len(*rules) != 1 {
		t.Fatal(rules, err)
	}
	if matched, reason := (*rules)[0].Matcher.MatchProtocol("tcp:192.0.2.1:80", "bittorrent"); !matched || reason != "bittorrent_protocol" {
		t.Fatal("negotiated BT rule not usable")
	}
	rows := []api.DetectResult{{UID: 7, RuleID: 1, MatchReason: "public_tracker"}}
	if err := c.ReportIllegal(&rows); err != nil {
		t.Fatal(err)
	}
	version.Store(0)
	if _, err := c.GetNodeInfo(); err != nil {
		t.Fatal(err)
	}
	if err := c.ReportIllegal(&rows); err == nil {
		t.Fatal("v2 event silently changed for an old panel")
	}
}
