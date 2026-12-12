package egress

import (
	"net/netip"
	"testing"
)

func TestRoutingContractValidation(t *testing.T) {
	cfg := Config{Version: 1, Enabled: true, FailurePolicy: "block", Outbounds: []Outbound{{ID: 7, Protocol: "socks", Address: "127.0.0.1", Port: 1080, UDP: true}}, Rules: []Rule{{Priority: 20, MatchType: "domain_suffix", Value: "Example.COM.", Network: "tcp", OutboundID: 7}, {Priority: 10, MatchType: "cidr", Value: "203.0.113.99/24", Network: "tcp,udp"}}}
	if e := cfg.Validate(); e != nil {
		t.Fatal(e)
	}
	if cfg.Rules[0].Value != "203.0.113.0/24" || cfg.Rules[1].Value != "example.com" {
		t.Fatal("rules were not canonicalized", cfg.Rules)
	}
	clone := cfg.Clone()
	revision := cfg.Revision()
	if revision != clone.Revision() || len(revision) != 64 {
		t.Fatal("invalid digest")
	}
	clone.Rules[1].Value = "another.example"
	if revision == clone.Revision() || revision != cfg.Revision() {
		t.Fatal("editing a cloned rule must change only the clone's revision")
	}
	bad := cfg
	bad.Rules = []Rule{{Priority: 1, MatchType: "domain", Value: "https://example.com", Network: "tcp"}}
	if bad.Validate() == nil {
		t.Fatal("URL accepted as domain")
	}
	bad = cfg
	bad.Rules = []Rule{{Priority: 1, MatchType: "domain", Value: "example.com", Network: "tcp", OutboundID: 999}}
	if bad.Validate() == nil {
		t.Fatal("dangling outbound reference accepted")
	}
	bad = cfg
	bad.Rules = []Rule{{Priority: 1, MatchType: "geosite", Value: "netflix", Network: "tcp", OutboundID: 7}}
	if bad.Validate() == nil {
		t.Fatal("unpinned geosite accepted")
	}
	bad = cfg
	bad.Enabled = false
	if bad.Validate() == nil {
		t.Fatal("disabled policy retained executable rules")
	}
	for _, value := range []string{"443-80", "0", "65536", "80,,443", "x"} {
		r := Rule{Priority: 1, MatchType: "domain", Value: "example.com", Network: "tcp", Port: value}
		if r.Validate() == nil {
			t.Fatal("invalid port accepted", value)
		}
	}
	for _, value := range []string{"https://127.0.0.1/", "https://[::1]/", "https://localhost/", "http://example.com/", "https://example.com:8443/", "https://user:password@example.com/"} {
		if ValidateProbeURL(value) == nil {
			t.Fatal("invalid probe URL accepted", value)
		}
	}
	for _, value := range []string{"https://9.9.9.9/", "https://example.com/probe"} {
		if e := ValidateProbeURL(value); e != nil {
			t.Fatal(value, e)
		}
	}
	for _, value := range []string{"127.0.0.1", "::ffff:127.0.0.1", "10.1.2.3", "100.64.1.1", "::1", "fc00::1", "fe80::1"} {
		if !PrivateIP(netip.MustParseAddr(value)) {
			t.Fatal("private address allowed", value)
		}
	}
}

func TestOutboundCredentialsAndSecurity(t *testing.T) {
	for _, o := range []Outbound{{ID: 1, Protocol: "socks", Address: "example.com", Port: 1080, Username: "user"}, {ID: 1, Protocol: "vless", Address: "example.com", Port: 443, UUID: "11111111-1111-4111-8111-111111111111", Security: "none"}, {ID: 1, Protocol: "vless", Address: "example.com", Port: 443, UUID: "password", Security: "tls", ServerName: "example.com"}} {
		if o.Validate() == nil {
			t.Fatal("invalid credentials/security accepted")
		}
	}
	o := Outbound{ID: 1, Protocol: "vless", Address: "example.com", Port: 443, UUID: "11111111-1111-4111-8111-111111111111", Security: "tls", ServerName: "example.com"}
	if e := o.Validate(); e != nil {
		t.Fatal(e)
	}
}
