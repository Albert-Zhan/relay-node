package certificates

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func testMaterial(t *testing.T, mutate func(*x509.Certificate)) Material {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	template := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), DNSNames: []string{"node.example.test", "*.example.test"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(30 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if mutate != nil {
		mutate(template)
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := KeyPEM(key)
	if err != nil {
		t.Fatal(err)
	}
	return Material{Fullchain: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), PrivateKey: private}
}
func TestDomainsAndMaterial(t *testing.T) {
	domains, err := Domains([]string{" Node.Example.TEST. ", "*.example.test", "node.example.test"})
	if err != nil || !reflect.DeepEqual(domains, []string{"*.example.test", "node.example.test"}) {
		t.Fatalf("%v %v", domains, err)
	}
	for _, bad := range []string{"localhost", "127.0.0.1", "https://example.test", "a..test", "-a.test", "a_.test", "*.*.test", "中文.test"} {
		if _, err := Domains([]string{bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if !Covers(domains, "one.example.test") || Covers(domains, "deep.one.example.test") {
		t.Fatal("wildcard coverage")
	}
	good := testMaterial(t, nil)
	if _, fp, err := Validate(good, domains, time.Now()); err != nil || len(fp) != 64 {
		t.Fatalf("valid: %v", err)
	}
	for name, mutate := range map[string]func(*x509.Certificate){
		"expired":     func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) },
		"future":      func(c *x509.Certificate) { c.NotBefore = time.Now().Add(time.Hour) },
		"ca":          func(c *x509.Certificate) { c.IsCA = true; c.BasicConstraintsValid = true },
		"client only": func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth} },
		"wrong SAN":   func(c *x509.Certificate) { c.DNSNames = []string{"other.invalid"} },
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := Validate(testMaterial(t, mutate), domains, time.Now()); err == nil {
				t.Fatal("accepted invalid material")
			}
		})
	}
	other := testMaterial(t, nil)
	good.PrivateKey = other.PrivateKey
	if _, _, err := Validate(good, domains, time.Now()); err == nil {
		t.Fatal("mismatched private key accepted")
	}
}
func TestRenewalLifetimeAndCredentials(t *testing.T) {
	now := time.Now()
	for _, days := range []int{90, 45, 7} {
		cert := &x509.Certificate{NotBefore: now, NotAfter: now.Add(time.Duration(days) * 24 * time.Hour)}
		want := time.Duration(days) * 24 * time.Hour / 3
		if days < 10 {
			want = time.Duration(days) * 24 * time.Hour / 2
		}
		if cert.NotAfter.Sub(FallbackRenewAt(cert)) != want {
			t.Fatalf("wrong renewal threshold for %dd", days)
		}
	}
	for name, cfg := range map[string]Config{"cloudflare": {Credentials: map[string]string{"api_token": "test"}}, "alidns": {Credentials: map[string]string{"access_key": "test", "secret_key": "test"}}, "dnspod": {Credentials: map[string]string{"api_key": "123,test"}}} {
		if err := ValidateProvider(name, cfg); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if ValidateProvider("cloudflare", Config{Credentials: map[string]string{"api_token": "test", "typo": "test"}}) == nil {
		t.Fatal("unknown credential accepted")
	}
}

func TestACMETransportPreservesClientTimeoutAndWorkerCancellation(t *testing.T) {
	for _, workerStops := range []bool{false, true} {
		t.Run(fmt.Sprint(workerStops), func(t *testing.T) {
			started := make(chan struct{})
			finished := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-r.Context().Done(); close(finished) }))
			defer server.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client := &http.Client{Timeout: time.Second, Transport: contextTransport{ctx: ctx, base: http.DefaultTransport}}
			if !workerStops {
				client.Timeout = 50 * time.Millisecond
			}
			done := make(chan error, 1)
			go func() {
				res, err := client.Get(server.URL)
				if res != nil {
					res.Body.Close()
				}
				done <- err
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("request did not start")
			}
			if workerStops {
				cancel()
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("request succeeded")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("cancellation lost")
			}
			select {
			case <-finished:
			case <-time.After(time.Second):
				t.Fatal("transport kept running")
			}
		})
	}
}

type recordingDNS struct{ presents, cleanups int }

func (p *recordingDNS) Present(string, string, string) error { p.presents++; return nil }
func (p *recordingDNS) CleanUp(string, string, string) error { p.cleanups++; return nil }
func TestStoppedJobSkipsNewRecordsButCleansExistingRecords(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	inner := new(recordingDNS)
	p := contextProvider{Provider: inner, ctx: ctx}
	if p.Present("node.example.test", "token", "key") == nil || inner.presents != 0 {
		t.Fatal("stopped job presented DNS record")
	}
	if p.CleanUp("node.example.test", "token", "key") != nil || inner.cleanups != 1 {
		t.Fatal("stopped job skipped cleanup")
	}
}
