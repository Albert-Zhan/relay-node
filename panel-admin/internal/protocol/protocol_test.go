package protocol

import (
	"crypto/mlkem"
	"encoding/base64"
	"encoding/json/v2"
	"strings"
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
	for _, kind := range []string{"vmess", "trojan", "ss2022", "vless"} {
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
	for _, tc := range []struct{ kind, transport, security string }{{"tuic", "tcp", "none"}, {"ss", "tcp", "none"}, {"vmess", "h2", "tls"}, {"vmess", "http", "tls"}, {"vmess", "tcp", "reality"}, {"ss2022", "ws", "none"}} {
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

func TestVLESSMatrixAndSecretBoundary(t *testing.T) {
	for _, transport := range []string{"tcp", "raw", "ws", "grpc", "httpupgrade", "xhttp", "splithttp"} {
		for _, security := range []string{"none", "tls", "reality"} {
			s := Settings{Port: 12345, Transport: transport, Security: security, ServerName: "localhost", Reality: &RealitySettings{Target: "localhost:443"}}
			err := Validate("vless", &s)
			unsupported := security == "reality" && (transport == "ws" || transport == "httpupgrade")
			if unsupported {
				if err == nil {
					t.Fatal("invalid REALITY transport accepted")
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s %s: %v", transport, security, err)
			}
			sort, runtime := Runtime("vless", s)
			if sort != 11 || runtime["enable_vless"] != true {
				t.Fatal(runtime)
			}
			client := ClientConfig("vless", "localhost", s, Credentials{UUID: "b3efab99-e4f8-447e-8093-980d382b0ac7"})
			b, err := json.Marshal(client)
			if err != nil {
				t.Fatal(err)
			}
			if s.Reality != nil && (strings.Contains(string(b), s.Reality.PrivateKey) || !strings.Contains(string(b), s.Reality.PublicKey)) {
				t.Fatal("REALITY export leaks private key or omits public key")
			}
		}
	}
	for _, transport := range []string{"tcp", "ws", "grpc", "httpupgrade", "xhttp"} {
		s := Settings{Port: 443, Transport: transport, Security: "none", Flow: "xtls-rprx-vision", VLESSEncryption: true}
		if err := Validate("vless", &s); err != nil {
			t.Fatal(err)
		}
		client, _ := json.Marshal(ClientConfig("vless", "localhost", s, Credentials{UUID: "id"}))
		if strings.Contains(string(client), s.VLESSKey) || !strings.Contains(string(client), "mlkem768x25519plus.native.1rtt.") {
			t.Fatal("VLESS Encryption export must contain public key only")
		}
		seed, _ := base64.RawURLEncoding.DecodeString(s.VLESSKey)
		key, _ := mlkem.NewDecapsulationKey768(seed)
		if !strings.HasSuffix(VLESSClientEncryption(s), base64.RawURLEncoding.EncodeToString(key.EncapsulationKey().Bytes())) {
			t.Fatal("incorrect public encapsulation key")
		}
	}
}
func TestVLESSValidationRejectsUnsafeOrIncompatibleSettings(t *testing.T) {
	tests := []Settings{
		{Port: 443, Transport: "ws", Security: "tls", Flow: "xtls-rprx-vision"},
		{Port: 443, Transport: "tcp", Security: "none", Flow: "xtls-rprx-vision"},
		{Port: 443, Security: "tls", Flow: "xtls-rprx-direct"},
		{Port: 443, Transport: "xhttp", Security: "tls", XHTTPMode: "bad"},
		{Port: 443, Security: "reality"},
		{Port: 443, Security: "reality", Reality: &RealitySettings{Target: "https://host/path", ServerNames: []string{"localhost"}}},
		{Port: 443, Security: "reality", Reality: &RealitySettings{Target: "localhost:443", ServerNames: []string{"*.example.com"}}},
		{Port: 443, Security: "reality", Reality: &RealitySettings{Target: "localhost:443", ServerNames: []string{"localhost"}, ShortIDs: []string{"abc"}}},
		{Port: 443, Security: "reality", Reality: &RealitySettings{Target: "localhost:443", ServerNames: []string{"localhost"}, PrivateKey: "private-secret-invalid"}},
		{Port: 443, Security: "reality", ServerName: "other.example", Reality: &RealitySettings{Target: "localhost:443", ServerNames: []string{"localhost"}}},
		{Port: 443, Security: "tls", VLESSEncryption: true, VLESSKey: "private-secret-invalid"},
	}
	for _, s := range tests {
		if err := Validate("vless", &s); err == nil || strings.Contains(err.Error(), "private-secret-invalid") {
			t.Fatalf("invalid or unsafe validation: %v", err)
		}
	}
}

func TestVisionUDP443IsClientOnly(t *testing.T) {
	s := Settings{Port: 443, Security: "tls", Flow: "xtls-rprx-vision", AllowUDP443: true}
	if err := Validate("vless", &s); err != nil {
		t.Fatal(err)
	}
	_, runtime := Runtime("vless", s)
	if runtime["flow"] != "xtls-rprx-vision" {
		t.Fatal("client suffix leaked into server flow")
	}
	client, _ := json.Marshal(ClientConfig("vless", "localhost", s, Credentials{UUID: "id"}))
	if !strings.Contains(string(client), "xtls-rprx-vision-udp443") || !strings.Contains(string(client), `"packetEncoding":"xudp"`) {
		t.Fatal("missing UDP443/XUDP client settings")
	}
}
