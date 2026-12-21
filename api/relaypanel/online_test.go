package relaypanel

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestOnlineBatchesResumeAfterFailureAndChangingSnapshot(t *testing.T) {
	var mu sync.Mutex
	var calls [][]api.OnlineUser
	failThird := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Data []api.OnlineUser `json:"data"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil {
			t.Error(err)
		}
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, body.Data)
		if len(body.Data) > onlineBatchSize {
			t.Error("oversized online batch", len(body.Data))
		}
		if failThird && len(calls) == 3 {
			w.WriteHeader(503)
			return
		}
		json.MarshalWrite(w, map[string]any{"ok": true, "data": nil})
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 1, Key: "test"})
	rows := make([]api.OnlineUser, 6501)
	for i := range rows {
		rows[i] = api.OnlineUser{UID: i + 2, IP: "203.0.113.1"}
	}
	if err := client.ReportNodeOnlineUsers(&rows); err == nil {
		t.Fatal("failed batch was acknowledged")
	}
	mu.Lock()
	if len(calls) != 3 || calls[2][0].UID != 2002 {
		t.Fatal("unexpected failed batch", len(calls))
	}
	failThird = false
	mu.Unlock()
	// The last acknowledged user disappears; a new low-ID user arrives. Resume
	// by position in the new snapshot, then wrap to include newly arrived rows.
	rows = append(rows[:1999], rows[2000:]...)
	rows = append(rows, api.OnlineUser{UID: 1, IP: "203.0.113.2"})
	slices.Reverse(rows)
	if err := client.WithContext(context.Background()).ReportNodeOnlineUsers(&rows); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls[3][0].UID != 2002 {
		t.Fatal("retry restarted at the front or skipped the failed batch")
	}
	seen := map[int]bool{}
	for _, batch := range calls[3:] {
		for _, row := range batch {
			seen[row.UID] = true
		}
	}
	for _, row := range rows {
		if !seen[row.UID] {
			t.Fatal("row starved", row.UID)
		}
	}
	if len(seen) != len(rows) {
		t.Fatal("snapshot changed during reporting")
	}
}

func TestOnlineEmptyAndCancelledReports(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Data []api.OnlineUser `json:"data"`
		}
		json.UnmarshalRead(r.Body, &body)
		if body.Data == nil {
			t.Error("empty online report encoded null")
		}
		fmt.Fprint(w, `{"ok":true,"data":null}`)
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 1, Key: "test"})
	empty := []api.OnlineUser{}
	if err := client.ReportNodeOnlineUsers(&empty); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rows := []api.OnlineUser{{UID: 1, IP: "203.0.113.1"}}
	if err := client.WithContext(ctx).ReportNodeOnlineUsers(&rows); err == nil {
		t.Fatal("cancelled report succeeded")
	}
	if calls.Load() != 1 {
		t.Fatal("cancelled report reached the panel")
	}
}
