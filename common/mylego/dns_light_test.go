//go:build dns_light

package mylego

import "testing"

func TestLightDNSProviderSelection(t *testing.T) {
	t.Setenv("CF_DNS_API_TOKEN", "local-test-token")
	t.Setenv("ALICLOUD_ACCESS_KEY", "local-test-key")
	t.Setenv("ALICLOUD_SECRET_KEY", "local-test-secret")
	t.Setenv("DNSPOD_API_KEY", "local-test-key")
	for _, name := range []string{"alidns", "cloudflare", "dnspod"} {
		if _, err := newDNSProvider(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := newDNSProvider("route53"); err == nil {
		t.Fatal("unsupported provider accepted")
	}
}
