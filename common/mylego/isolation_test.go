package mylego

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCertificatePathsAreInstanceScoped(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	t.Setenv("XRAY_LOCATION_CONFIG", first)
	a, err := New(&CertConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XRAY_LOCATION_CONFIG", second)
	b, err := New(&CertConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if a.path != filepath.Join(first, "cert") || b.path != filepath.Join(second, "cert") {
		t.Fatalf("paths: %s %s", a.path, b.path)
	}
}

func TestDNSCredentialsRestored(t *testing.T) {
	t.Setenv("RELAY_NODE_TEST_DNS_KEY", "original")
	client := &LegoCMD{C: &CertConfig{DNSEnv: map[string]string{"RELAY_NODE_TEST_DNS_KEY": "temporary"}}}
	cleanup, err := client.setDNSEnv()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("RELAY_NODE_TEST_DNS_KEY") != "temporary" {
		t.Fatal("temporary value not applied")
	}
	cleanup()
	if os.Getenv("RELAY_NODE_TEST_DNS_KEY") != "original" {
		t.Fatal("DNS credentials leaked")
	}
}
