package rule

import (
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
)

func TestBitTorrentCombinationActionsScopeAndHotUpdate(t *testing.T) {
	m := New()
	matcher, err := audit.Compile("protocol", "bittorrent", "block")
	if err != nil {
		t.Fatal(err)
	}
	rule := api.DetectRule{ID: 9, Matcher: matcher, Action: "block"}
	if err := m.UpdateRule("a", []api.DetectRule{rule}); err != nil {
		t.Fatal(err)
	}
	if !m.DetectConnection("a", "tcp:192.0.2.1:6881", "tcp:192.0.2.1:6881", "a|7", "bittorrent") {
		t.Fatal("BT protocol not blocked")
	}
	if !m.Detect("a", "udp:bttracker.debian.org:6969", "a|7") {
		t.Fatal("Tracker not blocked without sniffing")
	}
	if !m.DetectConnection("a", "tcp:example.com:443", "tcp:bttracker.debian.org:443", "a|7", "tls") {
		t.Fatal("original Tracker target was ignored")
	}
	if m.DetectConnection("b", "tcp:192.0.2.1:6881", "tcp:192.0.2.1:6881", "b|7", "bittorrent") {
		t.Fatal("another inbound inherited the rule")
	}
	rows, err := m.GetDetectResult("a")
	if err != nil || len(*rows) != 3 {
		t.Fatal(rows, err)
	}
	reasons := map[string]int{}
	for _, row := range *rows {
		if row.UID != 7 || row.RuleID != 9 || row.Action != "block" || row.Count != 1 {
			t.Fatal(row)
		}
		reasons[row.MatchReason]++
		if row.Destination == "tcp:example.com:443" {
			t.Fatal("reported the unmatched routing target")
		}
	}
	if reasons["bittorrent_protocol"] != 1 || reasons["public_tracker"] != 2 {
		t.Fatal(reasons)
	}
	rule.Action = "log"
	if err := m.UpdateRule("a", []api.DetectRule{rule}); err != nil {
		t.Fatal(err)
	}
	if m.DetectConnection("a", "tcp:192.0.2.1:6881", "tcp:192.0.2.1:6881", "a|7", "bittorrent") || m.Detect("a", "tcp:bttracker.debian.org:443", "a|7") {
		t.Fatal("log-only BT rule blocked a connection")
	}
	rows, _ = m.GetDetectResult("a")
	if len(*rows) != 2 {
		t.Fatal(rows)
	}
	for _, row := range *rows {
		if row.Action != "log" || row.MatchReason == "" {
			t.Fatal(row)
		}
	}
	if err := m.UpdateRule("a", nil); err != nil {
		t.Fatal(err)
	}
	if m.DetectConnection("a", "tcp:192.0.2.1:6881", "tcp:192.0.2.1:6881", "a|7", "bittorrent") || m.Detect("a", "tcp:bttracker.debian.org:443", "a|7") {
		t.Fatal("disabled rule remained active")
	}
}
