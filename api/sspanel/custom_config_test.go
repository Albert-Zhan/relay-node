package sspanel

import (
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestCustomConfigSupportsLegacyAndCurrentScalars(t *testing.T) {
	c := New(&api.Config{NodeID: 1})
	for _, raw := range []string{
		`{"offset_port_node":"8443","network":"tcp","enable_vless":"1","allow_insecure":"0"}`,
		`{"offset_port_node":8443,"network":"tcp","enable_vless":true,"allow_insecure":false}`,
		`{"offset_port_node":8443,"network":"tcp","enable_vless":1,"allow_insecure":0}`,
	} {
		node, err := c.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(raw)})
		if err != nil || node.Port != 8443 || node.NodeType != "Vless" {
			t.Fatalf("scalar compatibility: %v", err)
		}
	}
}

func TestNestedTransportOptionsOverrideFlatFields(t *testing.T) {
	c := New(&api.Config{NodeID: 1})
	for _, alias := range []string{"ws-opts", "ws_opts"} {
		raw := fmt.Sprintf(`{"offset_port_node":8443,"network":"ws","path":"/old","host":"tls.example.test",%q:{"path":"/nested","headers":{"Host":"ws.example.test","X-Test":"kept"}}}`, alias)
		node, err := c.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(raw)})
		if err != nil {
			t.Fatal(err)
		}
		if node.Path != "/nested" || node.Host != "tls.example.test" || node.Headers["Host"] != "ws.example.test" || node.Headers["X-Test"] != "kept" {
			t.Fatal("nested WS settings or TLS host were lost")
		}
	}
	for _, alias := range []string{"grpc-opts", "grpc_opts"} {
		raw := fmt.Sprintf(`{"offset_port_node":"8443","network":"grpc","servicename":"old",%q:{"grpc-service-name":"nested","authority":"grpc.example.test"}}`, alias)
		node, err := c.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(raw)})
		if err != nil || node.ServiceName != "nested" || node.Authority != "grpc.example.test" {
			t.Fatalf("nested gRPC settings lost: %v", err)
		}
	}
}

func TestCustomConfigRejectsInvalidPortsAndConflictingAliases(t *testing.T) {
	c := New(&api.Config{NodeID: 1})
	for _, port := range []string{`0`, `-1`, `65536`, `1.5`, `true`, `[]`, `{}`, `null`, `""`} {
		raw := fmt.Sprintf(`{"offset_port_node":%s,"network":"tcp"}`, port)
		if _, err := c.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(raw)}); err == nil {
			t.Fatalf("invalid port %s accepted", port)
		}
	}
	for _, raw := range []string{`null`, `[]`, `{"offset_port_node":8443,"ws-opts":{},"ws_opts":{}}`, `{"offset_port_node":8443,"grpc-opts":{},"grpc_opts":{}}`} {
		if _, err := c.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(raw)}); err == nil {
			t.Fatal("invalid config accepted")
		}
	}
}

func TestInvalidCustomConfigDoesNotCommitNodeETag(t *testing.T) {
	var mu sync.Mutex
	var headers []string
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		headers = append(headers, r.Header.Get("If-None-Match"))
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", "new-node")
		port := 65536
		if requests > 1 {
			port = 8443
		}
		fmt.Fprintf(w, `{"ret":1,"data":{"sort":11,"version":"2026.11","custom_config":{"offset_port_node":%d,"network":"tcp","enable_vless":true}}}`, port)
	}))
	defer server.Close()
	c := New(&api.Config{APIHost: server.URL, NodeID: 1})
	if _, err := c.GetNodeInfo(); err == nil {
		t.Fatal("invalid config accepted")
	}
	if node, err := c.GetNodeInfo(); err != nil || node.Port != 8443 || node.NodeType != "Vless" {
		t.Fatalf("valid retry rejected: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(headers) != 2 || headers[1] != "" {
		t.Fatal("invalid response committed its ETag")
	}
}
