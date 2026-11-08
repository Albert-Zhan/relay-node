package controller_test

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/service/controller"
	"github.com/xtls/xray-core/proxy/freedom"
	"github.com/xtls/xray-core/transport/internet"
)

func TestOutboundDNSStrategyNeedsOneSetting(t *testing.T) {
	for _, tc := range []struct {
		name string
		want internet.DomainStrategy
	}{
		{"", internet.DomainStrategy_AS_IS}, {"AsIs", internet.DomainStrategy_AS_IS},
		{"UseIP", internet.DomainStrategy_USE_IP}, {"UseIPv4", internet.DomainStrategy_USE_IP4},
		{"UseIPv6", internet.DomainStrategy_USE_IP6},
	} {
		built, err := controller.OutboundBuilder(&controller.Config{DNSType: tc.name}, &api.NodeInfo{NodeType: "Vless"}, "test")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := built.ProxySettings.GetInstance()
		if err != nil {
			t.Fatal(err)
		}
		if raw.(*freedom.Config).DomainStrategy != tc.want {
			t.Fatalf("%s was not applied", tc.name)
		}
	}
}

func TestInboundRejectsUnsupportedOptions(t *testing.T) {
	for _, tc := range []struct {
		name, cipher, header string
	}{
		{"plain_cipher", "plain", ""},
		{"none_cipher", "none", ""},
		{"unsupported_ss2022_multiuser", "2022-blake3-chacha20-poly1305", ""},
		{"traditional_aead", "aes-128-gcm", ""},
		{"removed_header", "2022-blake3-aes-128-gcm", `{"type":"srtp"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := &api.NodeInfo{NodeType: "Shadowsocks", Port: 12345, CypherMethod: tc.cipher, TransportProtocol: "tcp", Header: jsontext.Value(tc.header)}
			if _, err := controller.InboundBuilder(&controller.Config{}, node, "test"); err == nil {
				t.Fatal("removed option was silently accepted")
			}
		})
	}
}

func TestInboundBuildsShadowsocks2022(t *testing.T) {
	for _, tc := range []struct {
		cipher   string
		keyBytes int
	}{{"2022-blake3-aes-128-gcm", 16}, {"2022-blake3-aes-256-gcm", 32}} {
		t.Run(tc.cipher, func(t *testing.T) {
			node := &api.NodeInfo{NodeType: "Shadowsocks", Port: 12345, CypherMethod: tc.cipher, TransportProtocol: "tcp", ServerKey: base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", tc.keyBytes)))}
			if _, err := controller.InboundBuilder(&controller.Config{}, node, "test"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInboundRejectsUnsupportedNodeTypes(t *testing.T) {
	for _, nodeType := range []string{"V2ray", "Shadowsocks-Plugin", "dokodemo-door"} {
		t.Run(nodeType, func(t *testing.T) {
			if _, err := controller.InboundBuilder(&controller.Config{}, &api.NodeInfo{NodeType: nodeType, Port: 12345, TransportProtocol: "tcp"}, "test"); err == nil {
				t.Fatal("unsupported panel node type accepted")
			}
		})
	}
}

func TestPrivateDestinationPolicyIsExplicit(t *testing.T) {
	for _, allow := range []bool{false, true} {
		built, err := controller.OutboundBuilder(&controller.Config{AllowPrivateIP: allow}, &api.NodeInfo{NodeType: "Vless", Port: 12345}, "test")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := built.ProxySettings.GetInstance()
		if err != nil {
			t.Fatal(err)
		}
		rules := raw.(*freedom.Config).GetFinalRules()
		if !allow && len(rules) != 0 {
			t.Fatal("default private-IP policy was overridden")
		}
		if allow && (len(rules) != 1 || rules[0].GetAction() != freedom.RuleAction_Allow) {
			t.Fatal("private-IP opt-in was not applied")
		}
	}
}
