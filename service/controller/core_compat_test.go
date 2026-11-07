package controller_test

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"github.com/xtls/xray-core/proxy/freedom"
	"strings"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/service/controller"
)

func TestCoreMigrationRejectsRemovedOptions(t *testing.T) {
	for _, tc := range []struct {
		name, cipher, header string
		disableIV            bool
	}{
		{"plain_cipher", "plain", "", false},
		{"none_cipher", "none", "", false},
		{"unsupported_ss2022_multiuser", "2022-blake3-chacha20-poly1305", "", false},
		{"disabled_iv_check", "aes-128-gcm", "", true},
		{"removed_header", "aes-128-gcm", `{"type":"srtp"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := &api.NodeInfo{NodeType: "Shadowsocks", Port: 12345, CypherMethod: tc.cipher, TransportProtocol: "tcp", Header: jsontext.Value(tc.header)}
			if _, err := controller.InboundBuilder(&controller.Config{DisableIVCheck: tc.disableIV}, node, "test"); err == nil {
				t.Fatal("removed option was silently accepted")
			}
		})
	}
}

func TestCoreMigrationBuildsShadowsocks2022(t *testing.T) {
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
