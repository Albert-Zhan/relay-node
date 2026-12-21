package relaypanel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestRequestScopedDeadlineDoesNotCancelOtherWorkers(t *testing.T) {
	entered := make(chan struct{})
	stop := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/node/v1/traffic" {
			close(entered)
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true,"data":[]}`))
	}))
	defer s.Close()
	defer close(stop)
	client := New(&api.Config{MachineID: 7, APIHost: s.URL})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	report := client.WithContext(ctx).(*APIClient)
	done := make(chan error, 1)
	go func() { done <- report.ReportTrafficBatch("test", []api.UserTraffic{{UID: 1, Upload: 1}}) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("report did not reach test server")
	}
	if _, err := client.GetUserList(); err != nil {
		t.Fatal("report context leaked into sync", err)
	}
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := client.GetUserList(); err != nil {
		t.Fatal("expired report cancelled future sync", err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				client.setETag("users", "revision")
				client.FetchedUsersRevision()
				client.InvalidateCache()
				client.SetContext(context.Background())
			}
		})
	}
	wg.Wait()
}
