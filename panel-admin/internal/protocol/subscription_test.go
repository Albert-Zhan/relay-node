package protocol

import (
	"encoding/base64"
	"encoding/json/v2"
	"net/url"
	"strings"
	"testing"
)

func TestShareLinksPreserveClientParameters(t *testing.T) {
	c := Credentials{UUID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee", Password: "test-user-secret"}
	for _, transport := range []string{"tcp", "ws", "grpc", "httpupgrade", "xhttp"} {
		for _, security := range []string{"tls", "reality"} {
			if security == "reality" && (transport == "ws" || transport == "httpupgrade") {
				continue
			}
			t.Run(transport+"/"+security, func(t *testing.T) {
				s := Settings{Port: 443, PublicPort: 8443, Transport: transport, Security: security, ServerName: "sni.example.com", Path: "/中文 &?a=1+#", ServiceName: "服务/with?x=1", XHTTPMode: "stream-up", VLESSEncryption: true}
				if security == "reality" {
					s.Reality = &RealitySettings{Target: "dest.example.com:443", ShortIDs: []string{"aabb"}, Fingerprint: "firefox"}
				}
				if err := Validate("vless", &s); err != nil {
					t.Fatal(err)
				}
				if transport == "tcp" {
					s.Flow = "xtls-rprx-vision"
					s.AllowUDP443 = true
				}
				link, err := ShareLink("vless", "2001:db8::1", "节点 # &?/", s, c)
				if err != nil {
					t.Fatal(err)
				}
				u, err := url.Parse(link)
				if err != nil {
					t.Fatal(err)
				}
				q := u.Query()
				if u.Hostname() != "2001:db8::1" || u.Port() != "8443" || u.Fragment != "节点 # &?/" || u.User.Username() != c.UUID {
					t.Fatal("URL fields did not round-trip")
				}
				if q.Get("encryption") != VLESSClientEncryption(s) || q.Get("packetEncoding") != "xudp" || q.Get("security") != security || q.Get("sni") != s.ServerName {
					t.Fatal("VLESS parameters lost")
				}
				if strings.Contains(link, s.VLESSKey) {
					t.Fatal("private encryption seed leaked")
				}
				profile, err := json.Marshal(ClientProfile("vless", "2001:db8::1", "Test", s, c))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(profile), s.VLESSKey) || security == "reality" && strings.Contains(string(profile), s.Reality.PrivateKey) {
					t.Fatal("private key in client JSON")
				}
				if security == "reality" && (q.Get("pbk") != s.Reality.PublicKey || q.Get("sid") != "aabb" || q.Get("fp") != "firefox" || strings.Contains(link, s.Reality.PrivateKey)) {
					t.Fatal("REALITY client data mismatch")
				}
				switch transport {
				case "tcp":
					if q.Get("flow") != "xtls-rprx-vision-udp443" {
						t.Fatal("flow lost")
					}
				case "grpc":
					if q.Get("serviceName") != s.ServiceName {
						t.Fatal("service lost")
					}
				default:
					if q.Get("path") != s.Path {
						t.Fatal("path lost")
					}
				}
				if transport == "xhttp" && q.Get("mode") != "stream-up" {
					t.Fatal("XHTTP mode lost")
				}
			})
		}
	}
	for _, method := range []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm"} {
		s := Settings{Port: 443, Method: method}
		if err := Validate("ss2022", &s); err != nil {
			t.Fatal(err)
		}
		link, err := ShareLink("ss2022", "example.com", "中文 #", s, c)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		password, _ := u.User.Password()
		if u.User.Username() != method || password != s.ServerKey+":"+SS2022UserKey(c.Password, method) || strings.Contains(link, c.Password) {
			t.Fatal("SS2022 composite key encoding")
		}
		if !strings.Contains(link, "%3A") || strings.Contains(link, "+") {
			t.Fatal("SIP002 userinfo not percent encoded")
		}
	}
	s := Settings{Port: 443, Transport: "ws", Security: "tls", ServerName: "example.com", Path: "/test?x=1"}
	link, _ := ShareLink("trojan", "example.com", "Test", s, c)
	u, _ := url.Parse(link)
	if u.Scheme != "trojan" || u.User.Username() != c.UUID || u.Query().Get("path") != s.Path {
		t.Fatal("Trojan credentials/transport")
	}
	link, _ = ShareLink("vmess", "example.com", "Test", s, c)
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "vmess://"))
	if err != nil {
		t.Fatal(err)
	}
	var vm map[string]string
	if err = json.Unmarshal(data, &vm); err != nil {
		t.Fatal(err)
	}
	if vm["id"] != c.UUID || vm["net"] != "ws" || vm["path"] != s.Path || vm["tls"] != "tls" {
		t.Fatal("VMess fields lost")
	}
	s.Transport = "xhttp"
	if _, err := ShareLink("vmess", "example.com", "Test", s, c); err == nil {
		t.Fatal("lossy VMess XHTTP link accepted")
	}
}
