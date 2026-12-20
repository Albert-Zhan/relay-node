package relaypanel

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
)

func TestRoutingCacheDigestAndCredentialTransport(t *testing.T) {
	cfg := egress.Config{Version: egress.Version, FailurePolicy: "block", Outbounds: []egress.Outbound{}, Rules: []egress.Rule{}}
	var calls atomic.Int32
	var tamper atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+strings.Repeat("k", 64) || r.URL.RawQuery != "" {
			t.Error("credentials were not confined to Authorization")
		}
		if calls.Add(1) > 1 && !tamper.Load() {
			if r.Header.Get("If-None-Match") != "\""+cfg.Revision()+"\"" {
				t.Error("missing routing ETag")
			}
			w.WriteHeader(304)
			return
		}
		revision := cfg.Revision()
		if tamper.Load() {
			revision = strings.Repeat("0", 64)
		}
		json.MarshalWrite(w, egress.Bundle{Revision: revision, Config: cfg})
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 1, Key: strings.Repeat("k", 64)})
	first, e := client.GetRouting()
	if e != nil {
		t.Fatal(e)
	}
	second, e := client.GetRouting()
	if e != nil || second.Revision != first.Revision {
		t.Fatal("304 lost the valid snapshot", e)
	}
	tamper.Store(true)
	if _, e = client.GetRouting(); e == nil {
		t.Fatal("tampered routing digest accepted")
	}
	tamper.Store(false)
	if _, e = client.GetRouting(); e != nil {
		t.Fatal("bad response destroyed the last valid cache", e)
	}
}
