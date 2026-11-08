//go:build dns_full

package mylego

import "testing"

func TestFullDNSProviderSelection(t *testing.T) {
	t.Setenv("DO_AUTH_TOKEN", "local-test-token")
	if _, err := newDNSProvider("digitalocean"); err != nil {
		t.Fatal("full build cannot select an additional DNS provider", err)
	}
	if _, err := newDNSProvider("xrayr-unknown-provider"); err == nil {
		t.Fatal("unknown provider accepted")
	}
}
