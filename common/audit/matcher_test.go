package audit

import "testing"

func TestDestinationMatching(t *testing.T) {
	for _, tc := range []struct {
		kind, value, destination string
		want                     bool
	}{
		{"domain", "EXAMPLE.COM.", "tcp:example.com:443", true},
		{"domain", "example.com", "tcp:sub.example.com:443", false},
		{"domain_suffix", "example.com", "udp:a.b.example.com:443", true},
		{"domain_suffix", "example.com", "tcp:notexample.com:443", false},
		{"domain_suffix", "example.com", "tcp:example.com.evil.test:443", false},
		{"domain", "例子.中国", "tcp:xn--fsqu00a.xn--fiqs8s:443", true},
		{"ip", "192.0.2.1", "tcp:[::ffff:192.0.2.1]:80", true},
		{"cidr", "2001:db8::/32", "udp:[2001:db8::1]:53", true},
		{"cidr", "192.0.2.0/24", "tcp:192.0.3.1:80", false},
		{"regex", `^tcp:.*:443$`, "tcp:example.com:443", true},
	} {
		t.Run(tc.kind+tc.value+tc.destination, func(t *testing.T) {
			m, err := Compile(tc.kind, tc.value, "block")
			if err != nil {
				t.Fatal(err)
			}
			if m.Match(tc.destination) != tc.want {
				t.Fatal("unexpected match")
			}
		})
	}
	for _, tc := range []struct{ kind, value, action string }{
		{"regex", "", "block"}, {"regex", "   ", "block"}, {"regex", "[", "block"},
		{"domain", "https://example.com", "block"}, {"domain_suffix", "*.example.com", "block"},
		{"domain", "192.0.2.1", "block"}, {"ip", "fe80::1%eth0", "block"},
		{"cidr", "::ffff:192.0.2.0/120", "block"}, {"payload", "test", "block"}, {"regex", "ok", "ban"},
	} {
		if _, err := Compile(tc.kind, tc.value, tc.action); err == nil {
			t.Fatalf("accepted invalid rule: %+v", tc)
		}
	}
}
