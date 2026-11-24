package audit

import "testing"

func TestBitTorrentProtocolAndPublicTrackers(t *testing.T) {
	matcher, err := Compile("protocol", "BitTorrent", "block")
	if err != nil || matcher.Value != "bittorrent" {
		t.Fatal(matcher, err)
	}
	cases := []struct{ destination, protocol, reason string }{
		{"tcp:192.0.2.1:6881", "bittorrent", "bittorrent_protocol"},
		{"udp:192.0.2.1:12345", "bittorrent", "bittorrent_protocol"},
		{"tcp:bttracker.debian.org:443", "", "public_tracker"},
		{"udp:BTTRACKER.DEBIAN.ORG.:6969", "", "public_tracker"},
		{"tcp:sub.all4nothin.net:80", "", "public_tracker"},
		{"tcp:bttracker.debian.org:443", "bittorrent", "bittorrent_protocol"},
		{"tcp:sub.bttracker.debian.org:443", "", ""},
		{"tcp:notbttracker.debian.org:443", "", ""},
		{"tcp:bttracker.debian.org.example.com:443", "", ""},
		{"tcp:example.com:443", "tls", ""},
		{"tcp:192.0.2.1:6969", "", ""},
		{"tcp:[2001:db8::1]:6969", "", ""},
	}
	for _, tc := range cases {
		matched, reason := matcher.MatchProtocol(tc.destination, tc.protocol)
		if matched != (tc.reason != "") || reason != tc.reason {
			t.Errorf("%s / %s = %v, %q; want %q", tc.destination, tc.protocol, matched, reason, tc.reason)
		}
	}
	if len(trackerExact)+len(trackerSuffix) < 400 {
		t.Fatal("embedded Tracker snapshot is incomplete")
	}
	if _, err := Compile("protocol", "smtp", "block"); err == nil {
		t.Fatal("unsupported protocol accepted")
	}
}
