package sspanel

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/XrayR-project/XrayR/api"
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
	client := New(&api.Config{APIHost: server.URL, Key: "secret"})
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
