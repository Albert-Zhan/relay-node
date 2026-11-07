package protocol

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestSSPanelMasterPSK(t *testing.T) {
	// SHA3-256("abc") starts with these hex characters. SSPanel encodes
	// the ASCII hex prefix; encoding raw digest bytes is incompatible.
	for _, tc := range []struct{ method, hex string }{{"2022-blake3-aes-128-gcm", "3a985da74fe225b2"}, {"2022-blake3-aes-256-gcm", "3a985da74fe225b2045c172d6bd390bd"}} {
		if got := SS2022UserKey("abc", tc.method); got != base64.StdEncoding.EncodeToString([]byte(tc.hex)) {
			t.Fatalf("PSK mismatch: %s", got)
		}
	}
}
func TestProtocolBoundary(t *testing.T) {
	for _, kind := range []string{"vmess", "trojan", "ss2022"} {
		s := Settings{Port: 12345, PublicPort: 443}
		if err := Validate(kind, &s); err != nil {
			t.Fatal(err)
		}
		sort, runtime := Runtime(kind, s)
		if runtime["offset_port_node"] != 12345 || runtime["offset_port_user"] != 443 || sort == 0 {
			t.Fatal(runtime)
		}
		c := ClientConfig(kind, "example.com", s, Credentials{UUID: "test", Password: "abc"})
		if _, err := json.Marshal(c); err != nil {
			t.Fatal(err)
		}
		if kind == "trojan" && s.Security != "tls" {
			t.Fatal("Trojan requires TLS")
		}
		if kind == "ss2022" {
			k, _ := base64.StdEncoding.DecodeString(s.ServerKey)
			if len(k) != 16 {
				t.Fatal("invalid generated server key")
			}
		}
	}
	for _, tc := range []struct{ kind, transport, security string }{{"vless", "tcp", "none"}, {"tuic", "tcp", "none"}, {"ss", "tcp", "none"}, {"vmess", "h2", "tls"}, {"vmess", "http", "tls"}, {"vmess", "tcp", "reality"}, {"ss2022", "ws", "none"}} {
		s := Settings{Port: 443, Transport: tc.transport, Security: tc.security}
		if Validate(tc.kind, &s) == nil {
			t.Fatalf("unexpectedly accepted %+v", tc)
		}
	}
}
func TestValidAddress(t *testing.T) {
	for _, a := range []string{"example.com", "127.0.0.1", "::1", "node-1.example.com"} {
		if !ValidAddress(a) {
			t.Fatal(a)
		}
	}
	for _, a := range []string{"https://example.com", "a/b", "-abc.example", "a\r\nb", "", "abc..example"} {
		if ValidAddress(a) {
			t.Fatal(a)
		}
	}
}
