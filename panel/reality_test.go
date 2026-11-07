package panel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/XrayR-project/XrayR/service/controller"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
)

func TestREALITYVisionAccounting(t *testing.T) {
	// Both the REALITY camouflage destination and the user's HTTPS destination
	// are local. No public TLS service, DNS lookup or ACME account is needed.
	body := bytes.Repeat([]byte("local HTTPS payload\n"), 2048)
	https := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(body) }))
	https.EnableHTTP2 = true
	https.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	https.StartTLS()
	defer https.Close()
	port := availablePort(t)
	panelServer, state := panelAPI(t, port)
	state.vision.Store(true)
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cfg := runtimeConfig(panelServer.URL)
	cfg.NodesConfig[0].ControllerConfig.EnableREALITY = true
	cfg.NodesConfig[0].ControllerConfig.REALITYConfigs = &controller.REALITYConfig{
		Dest: https.Listener.Addr().String(), ServerNames: []string{"example.com"},
		PrivateKey: base64.RawURLEncoding.EncodeToString(key.Bytes()), ShortIds: []string{"0123456789abcdef"},
	}
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	raw := fmt.Sprintf(`{
		"log":{"loglevel":"none"},
		"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"127.0.0.1","port":%d,
		"users":[{"id":%q,"encryption":"none","flow":"xtls-rprx-vision"}]}]},
		"streamSettings":{"network":"tcp","security":"reality","realitySettings":{
		"serverName":"example.com","fingerprint":"chrome","publicKey":%q,"shortId":"0123456789abcdef"}}}]
	}`, port, testUUID, base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()))
	var clientConfig conf.Config
	if err := json.Unmarshal([]byte(raw), &clientConfig); err != nil {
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	target := https.Listener.Addr().(*net.TCPAddr)
	tunnel, err := core.Dial(ctx, client, xnet.TCPDestination(xnet.IPAddress(target.IP), xnet.Port(target.Port)))
	if err != nil {
		t.Fatal(err)
	}
	defer tunnel.Close()
	roots := x509.NewCertPool()
	roots.AddCert(https.Certificate())
	conn := tls.Client(tunnel, &tls.Config{RootCAs: roots, ServerName: "example.com", MinVersion: tls.VersionTLS13})
	if err := conn.HandshakeContext(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "GET / HTTP/1.1\r\nHost: example.com\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("HTTPS data mismatch: bytes=%d err=%v", len(got), err)
	}
	conn.Close()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	var upload, download int64
	for _, r := range state.reports {
		upload += r.Upload
		download += r.Download
	}
	if upload <= 0 || download < int64(len(body)) {
		t.Fatalf("REALITY traffic missing: up=%d down=%d", upload, download)
	}
}
