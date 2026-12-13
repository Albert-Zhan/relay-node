package controller_test

import (
	"encoding/base64"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	. "github.com/Albert-Zhan/relay-node/service/controller"
)

func TestBuildVmess(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Vmess",
		Port:              1145,
		SpeedLimit:        0,
		TransportProtocol: "ws",
		Host:              "test.test.tk",
		Path:              "v2ray",
		EnableTLS:         false,
	}
	_, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Error(err)
	}
}

func TestBuildTrojan(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Trojan",
		Port:              1145,
		SpeedLimit:        0,
		TransportProtocol: "tcp",
		Host:              "trojan.test.tk",
		Path:              "v2ray",
		EnableTLS:         false,
	}
	_, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Error(err)
	}
}

func TestBuildSS(t *testing.T) {
	nodeInfo := &api.NodeInfo{
		NodeType:          "Shadowsocks",
		CypherMethod:      "2022-blake3-aes-128-gcm",
		ServerKey:         base64.StdEncoding.EncodeToString(make([]byte, 16)),
		Port:              1145,
		SpeedLimit:        0,
		TransportProtocol: "tcp",
		Host:              "test.test.tk",
		Path:              "v2ray",
		EnableTLS:         false,
	}
	_, err := InboundBuilder(&Config{}, nodeInfo, "test_tag")
	if err != nil {
		t.Error(err)
	}
}
