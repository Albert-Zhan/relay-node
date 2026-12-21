package relaypanel

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestManagedTrafficIdentityAndConflict(t *testing.T) {
	conflict := false
	id := "12345678-1234-4321-8123-123456789abc"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/node/v1/traffic" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("incorrect managed traffic boundary")
		}
		var body struct {
			BatchID string            `json:"batch_id"`
			Data    []api.UserTraffic `json:"data"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil || body.BatchID != id || len(body.Data) != 1 || body.Data[0].Upload != 7 {
			t.Error("incorrect batch encoding", err)
		}
		if conflict {
			w.WriteHeader(409)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"ok":true,"batch_id":%q}`, id)
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL, Key: "secret"})
	if err := client.ReportTrafficBatch(id, []api.UserTraffic{{UID: 1, Upload: 7}}); err != nil {
		t.Fatal(err)
	}
	conflict = true
	err := client.ReportTrafficBatch(id, []api.UserTraffic{{UID: 1, Upload: 7}})
	var pending *api.CertificatePendingError
	if err == nil || errors.As(err, &pending) {
		t.Fatal("traffic conflict misclassified as pending certificate", err)
	}
}
func TestManagedTrafficPreservesCollectionTime(t *testing.T) {
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			BatchID     string            `json:"batch_id"`
			Data        []api.UserTraffic `json:"data"`
			CollectedAt int64             `json:"collected_at"`
		}
		if err := json.UnmarshalRead(r.Body, &body); err != nil || body.CollectedAt != at.Unix() || body.BatchID != "timed-batch" {
			t.Error("timestamp changed", body, err)
		}
		fmt.Fprint(w, `{"ok":true,"batch_id":"timed-batch"}`)
	}))
	defer server.Close()
	c := New(&api.Config{MachineID: 7, APIHost: server.URL, Key: "secret"})
	for range 2 {
		if err := c.ReportTrafficBatchAt("timed-batch", []api.UserTraffic{{UID: 1, Upload: 7}}, at); err != nil {
			t.Fatal(err)
		}
	}
}
