package panel

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestManagedCertificateWaitsWithoutBlockingOtherNodes(t *testing.T) {
	t.Setenv("XRAY_LOCATION_CONFIG", t.TempDir())
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	now := time.Now().UTC().Truncate(time.Second)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"node.example.test"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, _ := x509.MarshalPKCS8PrivateKey(key)
	fp := sha256.Sum256(der)
	bundle := api.CertificateBundle{ID: 1, Revision: 1, Fingerprint: hex.EncodeToString(fp[:]), NotAfter: template.NotAfter, Fullchain: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))}
	port, other := availablePort(t), availablePort(t)
	var ready atomic.Bool
	var applied atomic.Uint64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/node/v1/nodes/1/info", "/api/node/v1/nodes/2/info":
			managed := r.URL.Path == "/api/node/v1/nodes/1/info"
			listening := other
			custom := map[string]any{"enable_vless": true, "network": "tcp"}
			data := map[string]any{"sort": 11, "custom_config": custom}
			if managed {
				listening = port
				custom["security"] = "tls"
				custom["host"] = "node.example.test"
				revision := 0
				if ready.Load() {
					revision = 1
				}
				data["extensions"] = map[string]any{"relay_node": map[string]any{"version": 1, "certificate": api.CertificateReference{Source: "panel", ID: 1, Revision: uint64(revision), ServerName: "node.example.test"}}}
			}
			custom["offset_port_node"] = listening
			json.MarshalWrite(w, map[string]any{"ok": true, "data": data})
		case "/api/node/v1/users":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{map[string]any{"id": 1, "uuid": testUUID}}})
		case "/api/node/v1/certificate":
			if r.Header.Get("Authorization") != "Bearer test" || r.URL.RawQuery != "" {
				t.Error("certificate credentials exposed in query")
			}
			if !ready.Load() {
				w.WriteHeader(409)
				return
			}
			json.MarshalWrite(w, bundle)
		case "/api/node/v1/certificate/status":
			var status api.CertificateStatus
			if err := json.UnmarshalRead(r.Body, &status); err != nil {
				t.Error(err)
			}
			if status.Status == "applied" {
				applied.Store(status.Revision)
			}
			json.MarshalWrite(w, map[string]any{"ok": true})
		default:
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
		}
	}))
	defer server.Close()
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	second := runtimeConfig(server.URL).NodesConfig[0]
	second.ApiConfig.NodeID = 2
	second.ControllerConfig.UpdatePeriodic = 1
	cfg.NodesConfig = append(cfg.NodesConfig, second)
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if probe, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second); err == nil {
		probe.Close()
		t.Fatal("waiting node opened TLS listener")
	}
	echo := echoServer(t)
	connection, err := dialVLESS(t, other, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal("other node was blocked", err)
	}
	connection.Close()
	ready.Store(true)
	eventually(t, func() bool { return applied.Load() == 1 })
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(bundle.Fullchain))
	secure, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), &tls.Config{RootCAs: roots, ServerName: "node.example.test", MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal("waiting node did not install certificate", err)
	}
	secure.Close()
}

func TestReloadWithPendingCertificateKeepsActiveSession(t *testing.T) {
	t.Setenv("XRAY_LOCATION_CONFIG", t.TempDir())
	port := availablePort(t)
	old, _ := panelAPI(t, port)
	p := New(runtimeConfig(old.URL))
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	conn, err := dialVLESS(t, port, echoServer(t).Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/node/v1/nodes/1/info":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{
				"sort": 11, "custom_config": map[string]any{"enable_vless": true, "offset_port_node": port, "security": "tls", "host": "node.example.test"},
				"extensions": map[string]any{"relay_node": map[string]any{"version": 1, "certificate": api.CertificateReference{Source: "panel", ID: 1, ServerName: "node.example.test"}}},
			}})
		case "/api/node/v1/certificate":
			w.WriteHeader(http.StatusConflict)
		default:
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
		}
	}))
	defer next.Close()
	if err := p.Reload(runtimeConfig(next.URL)); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("reload must reject a missing certificate: %v", err)
	}
	conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(conn, "live"); err != nil {
		t.Fatal(err)
	}
	var buf [4]byte
	if _, err := io.ReadFull(conn, buf[:]); err != nil || string(buf[:]) != "live" {
		t.Fatal("existing session was interrupted", err)
	}
}
