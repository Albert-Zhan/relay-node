package mylego

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalACMEFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XRAY_LOCATION_CONFIG", dir)
	const domain = "node.example.test"
	client, err := New(&CertConfig{CertDomain: domain})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := checkCertFile(client.path, domain); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing cache: %v", err)
	}
	storage := NewCertificatesStorage(client.path)
	if err := storage.CreateRootFolder(); err != nil {
		t.Fatal(err)
	}
	if err := storage.WriteFile(domain, ".crt", []byte("cached certificate")); err != nil {
		t.Fatal(err)
	}
	if err := storage.WriteFile(domain, ".key", []byte("cached key")); err != nil {
		t.Fatal(err)
	}
	for _, get := range []func() (string, string, error){client.DNSCert, client.HTTPCert} {
		cert, key, err := get()
		if err != nil || cert != filepath.Join(dir, "cert", "certificates", domain+".crt") || key != filepath.Join(dir, "cert", "certificates", domain+".key") {
			t.Fatalf("cached pair: %s %s %v", cert, key, err)
		}
	}
	if err := storage.WriteFile(domain, ".key", nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.HTTPCert(); err == nil {
		t.Fatal("empty key accepted")
	}
}

func TestDuplicateDNSKeysRestoreEnvironment(t *testing.T) {
	const key = "RELAY_NODE_TEST_DNS_KEY"
	t.Setenv(key, "original")
	client := &LegoCMD{C: &CertConfig{DNSEnv: map[string]string{key: "a", "relay_node_test_dns_key": "b"}}}
	cleanup, err := client.setDNSEnv()
	if err == nil {
		cleanup()
		t.Fatal("ambiguous DNS keys accepted")
	}
	if os.Getenv(key) != "original" {
		t.Fatal("temporary credential retained after failure")
	}
}

func TestLegoPanicReturnsError(t *testing.T) {
	want := errors.New("issuance failed")
	fail := func() (err error) { defer recoverLego(&err); panic(want) }
	if !errors.Is(fail(), want) {
		t.Fatal("certificate error was lost")
	}
}
