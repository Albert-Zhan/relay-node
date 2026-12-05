package sspanel

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestAnyTLSDiscoveryAndTLSConstraints(t *testing.T) {
	client := New(&api.Config{NodeID: 7})
	node, err := client.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(18), CustomConfig: jsontext.Value(`{"offset_port_node":443,"network":"raw","udp":false,"anytls":{"padding_scheme":["stop=8"]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if node.NodeType != "AnyTLS" || !node.EnableTLS || !node.DisableUDP || node.TransportProtocol != "raw" || node.AnyTLS == nil || len(node.AnyTLS.PaddingScheme) != 1 {
		t.Fatalf("wrong AnyTLS discovery: %+v", node)
	}
	for _, custom := range []string{
		`{"offset_port_node":443,"security":"none"}`,
		`{"offset_port_node":443,"security":"reality"}`,
		`{"offset_port_node":443,"network":"ws"}`,
		`{"offset_port_node":443,"enable_vless":true}`,
		`{"offset_port_node":443,"header":{"type":"http"}}`,
		`{"offset_port_node":443,"anytls":{"padding_scheme":"invalid"}}`,
	} {
		if _, err := client.ParseSSPanelNodeInfo(&NodeInfoResponse{Sort: new(18), CustomConfig: jsontext.Value(custom)}); err == nil {
			t.Fatalf("invalid AnyTLS options accepted: %s", custom)
		}
	}
}
