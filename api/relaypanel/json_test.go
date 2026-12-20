package relaypanel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestHTTPResponseUsesStrictJSONV2(t *testing.T) {
	for _, body := range []string{
		`{"ok":true,"ok":true,"data":{"sort":11,"custom_config":{"offset_port_node":8443}}}`,
		`{"ok":true,"data":{"sort":11,"custom_config":{"offset_port_node":8443,"offset_port_node":443}}}`,
		"{\"ok\":true,\"msg\":\"private-\xff-value\",\"data\":{}}",
		`{"ok":true,"data":{"sort":"private-type-value"}}`,
	} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(body))
			}))
			defer server.Close()
			client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 1, Key: "test"})
			if _, err := client.GetNodeInfo(); err == nil {
				t.Fatal("ambiguous or invalid panel JSON accepted")
			} else if strings.Contains(err.Error(), "private-") {
				t.Fatal("JSON error exposed panel data")
			}
		})
	}
}
