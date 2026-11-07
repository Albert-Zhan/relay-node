package httpapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/certificates"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

type testIssuer func(context.Context, certificates.IssueRequest, func([]byte) error) (certificates.IssueResult, error)

func (f testIssuer) Process(ctx context.Context, r certificates.IssueRequest, save func([]byte) error) (certificates.IssueResult, error) {
	return f(ctx, r, save)
}
func panelTestMaterial(t *testing.T, host string) certificates.Material {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	now := time.Now().UTC().Truncate(time.Second)
	cert := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), DNSNames: []string{host}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := certificates.KeyPEM(key)
	if err != nil {
		t.Fatal(err)
	}
	return certificates.Material{Fullchain: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), PrivateKey: private}
}
func testCertificateIntegration(t *testing.T, s *Server, request func(string, string, any, map[string]string) *httptest.ResponseRecorder, check func(*httptest.ResponseRecorder, int) map[string]any) {
	t.Helper()
	ctx := context.Background()
	material := panelTestMaterial(t, "node.example.test")
	body := map[string]any{"name": "Uploaded certificate", "source": "upload", "domains": []string{"node.example.test"}, "fullchain": material.Fullchain, "private_key": material.PrivateKey}
	id := uint64(check(request("POST", "/api/admin/certificates", body, nil), 200)["id"].(float64))
	path := fmt.Sprintf("/api/admin/certificates/%d", id)
	list := request("GET", "/api/admin/certificates", nil, nil)
	check(list, 200)
	if strings.Contains(list.Body.String(), "PRIVATE KEY") || strings.Contains(list.Body.String(), "cipher") {
		t.Fatal("certificate secrets in admin list")
	}
	var profile store.Certificate
	s.Store.DB.First(&profile, id)
	if profile.Revision != 1 {
		t.Fatal("not published")
	}
	var version store.CertificateVersion
	s.Store.DB.First(&version, "certificate_id = ? AND revision = 1", id)
	if bytes.Contains(version.KeyCipher, []byte("PRIVATE KEY")) {
		t.Fatal("key not encrypted")
	}
	node := map[string]any{"name": "Managed TLS", "address": "node.example.test", "protocol": "vless", "enabled": true, "traffic_rate": 1, "certificate_id": id, "settings": map[string]any{"port": 14443, "transport": "tcp", "security": "tls", "server_name": "node.example.test"}}
	nid := uint64(check(request("POST", "/api/admin/nodes", node, nil), 200)["id"].(float64))
	np := fmt.Sprintf("/api/admin/nodes/%d", nid)
	key := check(request("GET", np, nil, nil), 200)["api_key"].(string)
	infoPath := fmt.Sprintf("/mod_mu/nodes/%d/info?key=%s", nid, key)
	info := request("GET", infoPath, nil, nil)
	view := check(info, 200)
	if !strings.Contains(info.Body.String(), `"extensions"`) || strings.Contains(info.Body.String(), "PRIVATE KEY") {
		t.Fatal(view)
	}
	etag := info.Header().Get("ETag")
	directPeer := "192.0.2.10:1234"
	managed := func(path, method, key string, body any, secure bool, forwarded string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.RemoteAddr = directPeer
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-Proto", forwarded)
		if secure {
			req.TLS = &tls.ConnectionState{}
		}
		out := httptest.NewRecorder()
		s.Router.ServeHTTP(out, req)
		return out
	}
	cp := "/api/node/v1/certificate"
	ack := cp + "/status"
	check(managed(cp, "GET", key, nil, false, "https"), 403) // spoofed proxy header
	originalURL := s.Config.PublicURL
	s.Config.PublicURL = "https://panel.test"
	check(managed(cp, "GET", key, nil, false, ""), 403) // PublicURL is not proof of transport
	directPeer = "127.0.0.1:1234"
	check(managed(cp, "GET", key, nil, false, "https"), 403) // a local reverse proxy is not a development origin
	s.Config.TrustedProxies = []string{"127.0.0.1"}
	check(managed(cp, "GET", key, nil, false, "https"), 200)
	s.Config.TrustedProxies = nil
	s.Config.PublicURL = "http://127.0.0.1:8080"
	check(managed(cp, "GET", key, nil, false, ""), 200)
	directPeer = "192.0.2.10:1234"
	s.Config.PublicURL = originalURL
	s.Config.TrustedProxies = []string{"192.0.2.10/32"}
	check(managed(cp, "GET", key, nil, false, "https"), 200)
	check(managed(cp, "GET", key, nil, false, "http"), 403)
	s.Config.TrustedProxies = nil
	check(managed(cp, "GET", strings.Repeat("0", 64), nil, true, ""), 401)
	fetched := managed(cp, "GET", key, nil, true, "")
	data := check(fetched, 200)
	if data["private_key"] != material.PrivateKey || fetched.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("certificate download")
	}
	status := map[string]any{"id": id, "revision": 1, "fingerprint": profile.Fingerprint, "status": "applied"}
	check(managed(ack, "POST", key, status, true, ""), 200)
	if request("GET", infoPath, nil, nil).Header().Get("ETag") != etag {
		t.Fatal("status churned config ETag")
	}
	status["id"] = id + 999
	check(managed(ack, "POST", key, status, true, ""), 403)
	status["id"] = id
	status["fingerprint"] = "invalid"
	check(managed(ack, "POST", key, status, true, ""), 400)
	check(request("DELETE", path, nil, nil), 400)
	// Failed upload is atomic and cannot damage the current version.
	body["private_key"] = "bad"
	check(request("PUT", path, body, nil), 400)
	fetched = managed(cp, "GET", key, nil, true, "")
	if check(fetched, 200)["revision"] != float64(1) {
		t.Fatal("bad update published")
	}
	fresh := panelTestMaterial(t, "node.example.test")
	body["fullchain"] = fresh.Fullchain
	body["private_key"] = fresh.PrivateKey
	check(request("PUT", path, body, nil), 200)
	s.Store.DB.First(&profile, id)
	status["revision"] = 2
	status["fingerprint"] = profile.Fingerprint
	check(managed(ack, "POST", key, status, true, ""), 200)
	status["revision"] = 1
	status["fingerprint"] = version.Fingerprint
	check(managed(ack, "POST", key, status, true, ""), 200)
	var binding store.NodeCertificate
	s.Store.DB.First(&binding, "node_id = ?", nid)
	if binding.AppliedRevision != 2 {
		t.Fatal("applied version regressed")
	}
	node["settings"].(map[string]any)["security"] = "reality"
	check(request("PUT", np, node, nil), 400)
	node["settings"].(map[string]any)["security"] = "tls"
	node["settings"].(map[string]any)["server_name"] = "wrong.example.test"
	check(request("PUT", np, node, nil), 400)
	check(request("DELETE", np, nil, nil), 200)
	check(request("DELETE", path, nil, nil), 200)

	// DNS work is entirely fake: no CA calls or external DNS writes in tests.
	dns := map[string]any{"name": "Automatic certificate", "source": "dns", "domains": []string{"auto.example.test"}, "provider": "cloudflare", "email": "admin@example.test", "credentials": map[string]string{"api_token": "secret-test-token"}}
	did := uint64(check(request("POST", "/api/admin/certificates", dns, nil), 200)["id"].(float64))
	manager := &certificates.Manager{Store: s.Store, Issuer: testIssuer(func(_ context.Context, _ certificates.IssueRequest, save func([]byte) error) (certificates.IssueResult, error) {
		if err := save([]byte("account-secret")); err != nil {
			return certificates.IssueResult{}, err
		}
		return certificates.IssueResult{}, errors.New("provider secret-test-token must never escape")
	})}
	manager.Tick(ctx)
	var automatic store.Certificate
	s.Store.DB.First(&automatic, did)
	if automatic.Failures != 1 || !automatic.NextCheckAt.After(time.Now()) || strings.Contains(automatic.LastError, "secret-test-token") {
		t.Fatal("durable retry", automatic.Failures, automatic.LastError)
	}
	account, err := s.Store.Box.Open(automatic.AccountCipher, "certificate.account.v1")
	if err != nil || string(account) != "account-secret" {
		t.Fatal("account not durable", err)
	}
	s.Store.DB.Model(&automatic).Update("next_check_at", time.Now().Add(-time.Minute))
	issued := panelTestMaterial(t, "auto.example.test")
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	manager.Issuer = testIssuer(func(_ context.Context, r certificates.IssueRequest, _ func([]byte) error) (certificates.IssueResult, error) {
		calls.Add(1)
		close(entered)
		<-release
		return certificates.IssueResult{Material: &issued, RenewAt: time.Now().Add(12 * time.Hour), NextCheck: time.Now().Add(time.Hour)}, nil
	})
	done := make(chan struct{})
	go func() { defer close(done); manager.Tick(ctx) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker blocked")
	}
	manager.Tick(ctx)
	if calls.Load() != 1 {
		t.Fatal("duplicate ACME jobs")
	}
	close(release)
	<-done
	s.Store.DB.First(&automatic, did)
	if automatic.Revision != 1 || automatic.Failures != 0 {
		t.Fatal("worker publish", automatic.Revision, automatic.LastError)
	}
	if err := manager.Publish(ctx, did, automatic.ConfigVersion-1, issued); err == nil {
		t.Fatal("stale configuration published")
	}
	s.Store.DB.Model(&automatic).Update("next_check_at", time.Now().Add(-time.Minute))
	manager.Issuer = testIssuer(func(context.Context, certificates.IssueRequest, func([]byte) error) (certificates.IssueResult, error) {
		panic("do not log credentials")
	})
	manager.Tick(ctx)
	s.Store.DB.First(&automatic, did)
	if automatic.Failures != 1 || automatic.Revision != 1 {
		t.Fatal("panic recovery lost existing version")
	}
	list = request("GET", "/api/admin/certificates", nil, nil)
	check(list, 200)
	if strings.Contains(list.Body.String(), "secret-test-token") || strings.Contains(list.Body.String(), "account-secret") {
		t.Fatal("credentials leaked")
	}
}
