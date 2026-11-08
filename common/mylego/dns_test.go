package mylego

import "testing"

func TestDNSProviderSelection(t *testing.T) {
	t.Setenv("CF_DNS_API_TOKEN", "local-test-token")
	t.Setenv("ALICLOUD_ACCESS_KEY", "local-test-key")
	t.Setenv("ALICLOUD_SECRET_KEY", "local-test-secret")
	t.Setenv("DNSPOD_API_KEY", "local-test-key")
	for _, name := range []string{"alidns", "cloudflare", "dnspod"} {
		if _, err := newDNSProvider(name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, name := range []string{"route53", "digitalocean", "azure", ""} {
		if _, err := newDNSProvider(name); err == nil {
			t.Errorf("unsupported provider %q accepted", name)
		}
	}
}
