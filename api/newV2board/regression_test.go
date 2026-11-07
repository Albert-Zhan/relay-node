package newV2board

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XrayR-project/XrayR/api"
)

func testClient(t *testing.T, h http.HandlerFunc) *APIClient {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return New(&api.Config{APIHost: s.URL, NodeID: 1, NodeType: "Vless", Key: "test"})
}

func TestEmptyUserListAndETag(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("ETag", `"bad"`)
			w.Write([]byte(`{"users":"invalid"}`))
			return
		}
		if calls == 2 && r.Header.Get("If-None-Match") != "" {
			t.Error("failed response ETag was cached")
		}
		w.Header().Set("ETag", `"good"`)
		if r.Header.Get("If-None-Match") == `"good"` {
			w.WriteHeader(304)
			return
		}
		w.Write([]byte(`{"users":[]}`))
	})
	if _, err := c.GetUserList(); err == nil {
		t.Fatal("invalid users accepted")
	}
	users, err := c.GetUserList()
	if err != nil || users == nil || len(*users) != 0 {
		t.Fatalf("valid empty users: %v %v", users, err)
	}
	if _, err := c.GetUserList(); err == nil || err.Error() != api.UserNotModified {
		t.Fatalf("304: %v", err)
	}
}

func TestInvalidNodeDoesNotCommitETag(t *testing.T) {
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("If-None-Match") != "" {
			t.Error("invalid node ETag was cached")
		}
		w.Header().Set("ETag", `"node"`)
		w.Write([]byte(`{"server_port":"invalid","network":"tcp"}`))
	})
	for i := 0; i < 2; i++ {
		if _, err := c.GetNodeInfo(); err == nil {
			t.Fatal("invalid node accepted")
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
}

func TestMalformedRemoteRuleReturnsError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"server_port":12345,"network":"tcp","routes":[{"action":"block","match":["["]}]}`))
	})
	if _, err := c.GetNodeInfo(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetNodeRule(); err == nil {
		t.Fatal("invalid regexp accepted")
	}
}

func TestRequestCancellation(t *testing.T) {
	entered := make(chan struct{})
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { close(entered); <-r.Context().Done() })
	ctx, cancel := context.WithCancel(context.Background())
	c.SetContext(ctx)
	done := make(chan error, 1)
	go func() { _, err := c.GetUserList(); done <- err }()
	<-entered
	cancel()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "canceled") {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("request did not cancel")
	}
}

func TestInvalidLocalRulesDoNotPanic(t *testing.T) {
	c := New(&api.Config{RuleListPath: t.TempDir() + "/missing"})
	if _, err := c.GetNodeInfo(); err == nil {
		t.Fatal("missing local rule file accepted")
	}
}
