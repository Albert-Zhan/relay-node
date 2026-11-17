package panel

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
)

func TestUpgradedCoreProtocolsAndMux(t *testing.T) {
	for _, tc := range []struct {
		name, nodeType, protocol, network, cipher string
		mux                                       bool
		keyBytes                                  int
	}{
		{"vmess_ws_mux", "Vmess", "vmess", "ws", "", true, 0},
		{"vless_grpc", "Vless", "vless", "grpc", "", false, 0},
		{"vless_httpupgrade", "Vless", "vless", "httpupgrade", "", false, 0},
		{"trojan_tls", "Trojan", "trojan", "tcp", "", false, 0},
		{"hysteria2_salamander", "Hysteria2", "hysteria", "hysteria", "", false, 0},
		{"ss2022_aes128", "Shadowsocks", "shadowsocks", "tcp", "2022-blake3-aes-128-gcm", false, 16},
		{"ss2022_aes256", "Shadowsocks", "shadowsocks", "tcp", "2022-blake3-aes-256-gcm", false, 32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			echo := echoServer(t)
			port := availablePort(t)
			if tc.protocol == "hysteria" {
				udp, err := net.ListenPacket("udp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				port = udp.LocalAddr().(*net.UDPAddr).Port
				udp.Close()
			}
			server, state := panelAPI(t, port)
			key := base64.StdEncoding.EncodeToString(make([]byte, tc.keyBytes))
			sort := 11
			if tc.nodeType == "Trojan" {
				sort = 14
			} else if tc.nodeType == "Hysteria2" {
				sort = 15
			} else if tc.nodeType == "Shadowsocks" {
				sort = 1
			}
			options := map[string]any{"sort": sort, "enable_vless": tc.nodeType == "Vless", "network": tc.network, "cipher": tc.cipher, "server_key": key}
			mask := map[string]any{"type": "salamander", "settings": map[string]string{"password": "loopback-test-mask"}}
			if tc.protocol == "hysteria" {
				options["hysteria2"] = map[string]any{"version": 2, "udpIdleTimeout": 60, "finalmask": map[string]any{"udp": []any{mask}}}
			}
			state.overrides.Store(options)
			cfg := runtimeConfig(server.URL)
			var pinnedCertificate string
			if tc.protocol == "trojan" || tc.protocol == "hysteria" {
				https := httptest.NewTLSServer(nil)
				defer https.Close()
				cert := https.TLS.Certificates[0]
				digest := sha256.Sum256(cert.Certificate[0])
				pinnedCertificate = hex.EncodeToString(digest[:])
				key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
				if err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				defaultConfig, err := (&FileConfig{Connection: Connection{APIHost: server.URL, Key: "test", NodeID: 1}, Backend: &BackendConfig{Controller: *cfg.NodesConfig[0].ControllerConfig}}).RuntimeConfig(dir)
				if err != nil {
					t.Fatal(err)
				}
				cfg = defaultConfig
				certDir := filepath.Join(dir, "certs", "1")
				if err := os.MkdirAll(certDir, 0700); err != nil {
					t.Fatal(err)
				}
				certFile, keyFile := filepath.Join(certDir, "fullchain.pem"), filepath.Join(certDir, "privkey.pem")
				if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p := New(cfg)
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			user := map[string]any{"id": testUUID, "encryption": "none", "security": "auto"}
			settings := map[string]any{"vnext": []any{map[string]any{"address": "127.0.0.1", "port": port, "users": []any{user}}}}
			if tc.protocol == "shadowsocks" {
				password := testUUID
				if tc.keyBytes > 0 {
					password = key + ":" + base64.StdEncoding.EncodeToString([]byte(testUUID[:tc.keyBytes]))
				}
				settings = map[string]any{"servers": []any{map[string]any{"address": "127.0.0.1", "port": port, "method": tc.cipher, "password": password}}}
			}
			out := map[string]any{"protocol": tc.protocol, "settings": settings, "streamSettings": map[string]any{"network": tc.network}}
			if tc.protocol == "trojan" {
				out["settings"] = map[string]any{"servers": []any{map[string]any{"address": "127.0.0.1", "port": port, "password": testUUID}}}
				out["streamSettings"] = map[string]any{"network": "tcp", "security": "tls", "tlsSettings": map[string]any{"pinnedPeerCertSha256": pinnedCertificate}}
			}
			if tc.protocol == "hysteria" {
				out["settings"] = map[string]any{"version": 2, "address": "127.0.0.1", "port": port}
				out["streamSettings"] = map[string]any{"network": "hysteria", "security": "tls",
					"tlsSettings":      map[string]any{"pinnedPeerCertSha256": pinnedCertificate},
					"hysteriaSettings": map[string]any{"version": 2, "auth": testUUID},
					"finalmask":        map[string]any{"udp": []any{mask}}}
			}
			if tc.mux {
				out["mux"] = map[string]any{"enabled": true, "concurrency": 2}
			}
			raw, err := json.Marshal(map[string]any{"log": map[string]any{"loglevel": "none"}, "outbounds": []any{out}})
			if err != nil {
				t.Fatal(err)
			}
			var clientConfig conf.Config
			if err := json.Unmarshal(raw, &clientConfig); err != nil {
				t.Fatal(err)
			}
			built, err := clientConfig.Build()
			if err != nil {
				t.Fatal(err)
			}
			client, err := core.New(built)
			if err != nil {
				t.Fatal(err)
			}
			if err := client.Start(); err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			target := echo.Addr().(*net.TCPAddr)
			conn, err := core.Dial(ctx, client, xnet.TCPDestination(xnet.IPAddress(target.IP), xnet.Port(target.Port)))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := io.WriteString(conn, "ping"); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, 4)
			if _, err := io.ReadFull(conn, got); err != nil || string(got) != "ping" {
				t.Fatalf("forwarding failed: %q %v", got, err)
			}
			manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
			online, err := manager.Limiter.GetOnlineDevice(p.controllers[0].Tag)
			if err != nil || len(*online) != 1 || (*online)[0].UID != 1 {
				t.Fatalf("policy not applied: %v %v", online, err)
			}
			conn.Close()
			if tc.protocol == "shadowsocks" || tc.protocol == "hysteria" || tc.mux {
				udp, err := net.ListenPacket("udp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer udp.Close()
				go func() {
					b := make([]byte, 128)
					n, peer, err := udp.ReadFrom(b)
					if err == nil {
						udp.WriteTo(b[:n], peer)
					}
				}()
				addr := udp.LocalAddr().(*net.UDPAddr)
				tunnel, err := core.Dial(ctx, client, xnet.UDPDestination(xnet.IPAddress(addr.IP), xnet.Port(addr.Port)))
				if err != nil {
					t.Fatal(err)
				}
				defer tunnel.Close()
				if _, err := tunnel.Write([]byte("udp!")); err != nil {
					t.Fatal(err)
				}
				received := make(chan error, 1)
				go func() {
					b := make([]byte, 4)
					_, err := io.ReadFull(tunnel, b)
					if err == nil && string(b) != "udp!" {
						err = fmt.Errorf("bad UDP payload")
					}
					received <- err
				}()
				select {
				case err := <-received:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					tunnel.Close()
					t.Fatal("UDP forwarding timed out")
				}
				tunnel.Close()
			}
			if err := p.Close(); err != nil {
				t.Fatal(err)
			}
			state.mu.Lock()
			defer state.mu.Unlock()
			var up, down int64
			for _, report := range state.reports {
				up += report.Upload
				down += report.Download
			}
			if up < 4 || down < 4 {
				t.Fatal(fmt.Sprintf("missing accounting: up=%d down=%d", up, down))
			}
		})
	}
}
