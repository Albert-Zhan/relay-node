//go:build !dns_full

package mylego

import (
	"strings"
	"testing"
)

func TestDefaultDNSProviderSelection(t *testing.T) {
	t.Setenv("CF_DNS_API_TOKEN", "local-test-token")
	t.Setenv("ALICLOUD_ACCESS_KEY", "local-test-key")
	t.Setenv("ALICLOUD_SECRET_KEY", "local-test-secret")
	t.Setenv("DNSPOD_API_KEY", "local-test-key")
	for _, name := range []string{"alidns", "cloudflare", "dnspod"} {
		if _, err := newDNSProvider(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := newDNSProvider("route53"); err == nil || !strings.Contains(err.Error(), "-tags=dns_full") {
		t.Fatal("unsupported provider did not explain how to build support", err)
	}
}
