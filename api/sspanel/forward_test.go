package sspanel

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestManagedTunnelListenerRequiresVersionedPrivateAddress(t *testing.T) {
	for _, tc := range []struct {
		version int
		ip      string
		valid   bool
	}{{1, "10.200.0.2", true}, {0, "10.200.0.2", false}, {2, "10.200.0.2", false}, {1, "0.0.0.0", false}, {1, "8.8.8.8", false}, {1, "10.0.0.1; bad", false}} {
		response := &NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(`{"offset_port_node":443}`), Extensions: jsontext.Value(fmt.Sprintf(`{"relay_node":{"version":1,"listen_ip_version":%d,"listen_ip":%q}}`, tc.version, tc.ip))}
		node, err := New(&api.Config{NodeID: 1}).ParseSSPanelNodeInfo(response)
		if tc.valid && (err != nil || node.ListenIP != tc.ip) {
			t.Fatal(node, err)
		}
		if !tc.valid && err == nil {
			t.Fatal("invalid tunnel listener accepted", tc)
		}
	}
}
