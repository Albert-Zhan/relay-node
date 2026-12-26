package relaypanel

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestRelayPanelNodeTypesAreDiscoveredWithoutLocalProtocol(t *testing.T) {
	for _, tc := range []struct {
		sort         int
		custom, kind string
		tls          bool
	}{
		{11, `{"offset_port_node":8443}`, "Vmess", false},
		{14, `{"offset_port_node":8443}`, "Trojan", true},
		{1, fmt.Sprintf(`{"offset_port_node":8443,"method":"2022-blake3-aes-128-gcm","server_key":%q}`, base64.StdEncoding.EncodeToString(make([]byte, 16))), "Shadowsocks", false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/node/v1/nodes/7/info" || r.Header.Get("Authorization") != "Bearer test-key" || r.URL.Query().Has("key") {
				t.Error("wrong discovery request")
			}
			w.Header().Set("Content-Type", "application/json")
			extensions := `{}`
			if tc.tls {
				extensions = `{"relay_node":{"version":1,"certificate":{"source":"panel","id":3,"revision":1,"server_name":"node.example.com"}}}`
			}
			fmt.Fprintf(w, `{"ok":true,"data":{"sort":%d,"extensions":%s,"custom_config":%s}}`, tc.sort, extensions, tc.custom)
		}))
		client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 7, Key: "test-key"})
		node, err := client.GetNodeInfo()
		server.Close()
		if err != nil {
			t.Fatal(err)
		}
		if node.NodeType != tc.kind || node.EnableTLS != tc.tls || node.TransportProtocol != "tcp" || node.Port != 8443 {
			t.Fatalf("wrong discovered node: kind=%s TLS=%v", node.NodeType, node.EnableTLS)
		}
	}
}

func TestUnsupportedNodesAndTransportsGiveSafeStartupGuidance(t *testing.T) {
	for _, tc := range []struct {
		sort         *int
		custom, want string
	}{
		{nil, `{}`, "missing sort"},
		{new(0), `{}`, "traditional Shadowsocks"},
		{new(2), `{}`, "TUIC"},
		{new(3), `{}`, "sort=3"},
		{new(11), `{"offset_port_node":443,"network":"h2"}`, "h2/http"},
		{new(11), `{"offset_port_node":443,"network":"http"}`, "BOTH panel subscription and node"},
		{new(11), `{"offset_port_node":443,"security":"xtls"}`, "legacy security=xtls"},
		{new(11), `{"offset_port_node":443,"network":"secret-untrusted-value"}`, "unsupported RelayPanel transport"},
		{new(1), `{"offset_port_node":443,"method":"2022-blake3-aes-128-gcm","server_key":"secret-untrusted-value"}`, "server_key"},
	} {
		client := New(&api.Config{NodeID: 7})
		_, err := client.ParseNodeInfo(&NodeInfoResponse{Sort: tc.sort, CustomConfig: jsontext.Value(tc.custom)})
		wrapped := api.WrapPanelError(err, 7, "fetch_node")
		if wrapped == nil || !strings.Contains(wrapped.Error(), tc.want) || strings.Contains(wrapped.Error(), "secret-untrusted-value") {
			t.Fatalf("missing or unsafe guidance: %v", wrapped)
		}
	}
}

func TestRelayPanelHysteria2Node(t *testing.T) {
	client := New(&api.Config{NodeID: 7})
	custom := `{"offset_port_node":"8443","offset_port_user":"443","host":"node.example.com","allow_insecure":false,
		"hysteria2":{"version":2,"udpIdleTimeout":90,"masquerade":{"type":"404"},"finalmask":{"udp":[{"type":"salamander","settings":{"password":"test-mask"}}],"quicParams":{"congestion":"bbr"}},"portHopping":{"enabled":false,"autoConfigureFirewall":false,"ports":""}}}`
	node, err := client.ParseNodeInfo(&NodeInfoResponse{Sort: new(15), CustomConfig: jsontext.Value(custom)})
	want := api.Hysteria2Config{UDPIdleTimeout: 90, Congestion: "bbr", Salamander: "test-mask"}
	if err != nil || node.NodeType != "Hysteria2" || !node.EnableTLS || node.Port != 8443 ||
		node.TransportProtocol != "hysteria" || node.Hysteria2 == nil || *node.Hysteria2 != want {
		t.Fatalf("Hysteria2 settings were not discovered: %v", err)
	}
	for _, input := range []string{
		`{"offset_port_node":443}`,
		`{"offset_port_node":443,"security":"none","hysteria2":{"version":2}}`,
		`{"offset_port_node":443,"hysteria2":{"version":1}}`,
		`{"offset_port_node":443,"hysteria2":{"version":2,"portHopping":{"enabled":true,"ports":"443-445"}}}`,
		`{"offset_port_node":443,"hysteria2":{"version":2,"masquerade":{"type":"file","dir":"sensitive-file-path"}}}`,
	} {
		_, err := client.ParseNodeInfo(&NodeInfoResponse{Sort: new(15), CustomConfig: jsontext.Value(input)})
		if err == nil || strings.Contains(err.Error(), "sensitive-file-path") {
			t.Fatalf("expected a safe configuration error, got %v", err)
		}
	}
}

func TestSS2022RejectsWrongMethodAndKeyLengths(t *testing.T) {
	for _, tc := range []struct {
		method string
		length int
	}{{"aes-128-gcm", 16}, {"2022-blake3-aes-128-gcm", 32}, {"2022-blake3-aes-256-gcm", 16}, {"2022-blake3-chacha20-poly1305", 32}} {
		raw := fmt.Sprintf(`{"offset_port_node":443,"method":%q,"server_key":%q}`, tc.method, base64.StdEncoding.EncodeToString(make([]byte, tc.length)))
		if _, err := New(&api.Config{}).ParseNodeInfo(&NodeInfoResponse{Sort: new(1), CustomConfig: jsontext.Value(raw)}); err == nil {
			t.Fatal("unsupported SS2022 configuration accepted")
		}
	}
}

func TestCustomVLESSModesAndSafeValidation(t *testing.T) {
	for _, mode := range []string{"auto", "packet-up", "stream-up", "stream-one"} {
		custom := fmt.Sprintf(`{"offset_port_node":443,"enable_vless":true,"network":"xhttp","security":"tls","xhttp-opts":{"mode":%q}}`, mode)
		node, err := New(&api.Config{}).ParseNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(custom)})
		if err != nil || node.XHTTPMode != mode || node.VlessDecryption != "none" {
			t.Fatalf("incorrect XHTTP config: %v", err)
		}
		alias := strings.ReplaceAll(custom, "xhttp-opts", "xhttp_opts")
		parsed, err := New(&api.Config{}).ParseNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(alias)})
		if err != nil || parsed.XHTTPMode != mode {
			t.Fatalf("XHTTP alias lost: %v", err)
		}
	}
	for _, custom := range []string{
		`{"enable_vless":true,"network":"ws","security":"tls","flow":"xtls-rprx-vision"}`,
		`{"enable_vless":true,"vless_decryption":"private-secret-invalid"}`,
		`{"vless_decryption":"none"}`,
		`{"enable_vless":true,"network":"xhttp","xhttp-opts":{"mode":"bad"}}`,
		`{"enable_vless":true,"network":"ws","security":"reality","reality-opts":{}}`,
	} {
		custom = strings.TrimSuffix(custom, "}") + `,"offset_port_node":443}`
		_, err := New(&api.Config{}).ParseNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(custom)})
		if err == nil || strings.Contains(err.Error(), "private-secret-invalid") {
			t.Fatalf("invalid or unsafe config error: %v", err)
		}
	}
}

func TestNodeAndUserRateConversion(t *testing.T) {
	c := New(&api.Config{NodeID: 1})
	for _, tc := range []struct {
		mbps    float64
		want    uint64
		invalid bool
	}{
		{0, 0, false}, {500, 62500000, false}, {0.5, 62500, false}, {-1, 0, true}, {1e-9, 0, true}, {1e26, 0, true},
	} {
		n, nodeErr := c.ParseNodeInfo(&NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(`{"offset_port_node":443}`), SpeedLimit: tc.mbps})
		users, userErr := c.ParseUserListResponse(&[]UserResponse{{ID: 1, SpeedLimit: tc.mbps}})
		if (nodeErr != nil) != tc.invalid || (userErr != nil) != tc.invalid {
			t.Fatalf("rate %v: node %v, user %v", tc.mbps, nodeErr, userErr)
		}
		if !tc.invalid && (n.SpeedLimit != tc.want || (*users)[0].SpeedLimit != tc.want) {
			t.Fatalf("rate %v converted incorrectly", tc.mbps)
		}
	}
}

func TestManagedIPv6(t *testing.T) {
	for _, tc := range []struct {
		v4, v6 string
		valid  bool
	}{
		{"10.1.0.2", "fd00::2", true}, {"", "fd00::2", true},
		{"10.1.0.2", "", false}, {"", "2001:db8::2", false},
		{"", "::ffff:10.0.0.2", false}, {"", "fd00::2%rf1", false},
		{"0.0.0.0", "fd00::2", false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"ok":true,"data":{"sort":11,"extensions":{"relay_node":{"version":1,"listen_ip_version":2,"listen_ip":%q,"listen_ipv6":%q}},"custom_config":{"offset_port_node":8443}}}`, tc.v4, tc.v6)
		}))
		client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 7, Key: "test-key"})
		node, err := client.GetNodeInfo()
		server.Close()
		if tc.valid != (err == nil) || err == nil && (node.ListenIP != tc.v4 || node.ListenIPv6 != tc.v6) {
			t.Fatalf("unexpected managed addresses for %+v: %v", tc, err)
		}
	}
}
