package rule

import (
	"regexp"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/audit"
)

func TestRulesRetainLastGoodAndAggregateActions(t *testing.T) {
	m := New()
	matcher, _ := audit.Compile("domain_suffix", "example.com", "log")
	rules := []api.DetectRule{{ID: 1, Matcher: matcher, Action: "log"}}
	if err := m.UpdateRule("node", rules); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateRule("node", []api.DetectRule{{ID: 9, Pattern: regexp.MustCompile("")}}); err == nil {
		t.Fatal("empty rule accepted")
	}
	for range 2 {
		if m.Detect("node", "tcp:a.example.com:443", "node|42") {
			t.Fatal("log-only rule blocked")
		}
	}
	rows, _ := m.GetDetectResult("node")
	if len(*rows) != 1 || (*rows)[0].Count != 2 || (*rows)[0].UID != 42 || (*rows)[0].EventID == "" {
		t.Fatal(rows)
	}
	if m.Detect("other", "tcp:a.example.com:443", "other|42") {
		t.Fatal("cross-node match")
	}
	empty, _ := m.GetDetectResult("node")
	if len(*empty) != 0 {
		t.Fatal("results not drained")
	}
	rules = append(rules, api.DetectRule{ID: 2, Pattern: regexp.MustCompile("example"), Action: "block"})
	m.UpdateRule("node", rules)
	if !m.Detect("node", "tcp:example.com:443", "node|42") {
		t.Fatal("block rule ignored after log rule")
	}
	rows, _ = m.GetDetectResult("node")
	if len(*rows) != 2 {
		t.Fatal("not all matching rules logged")
	}
	m.UpdateRule("node", nil)
	if m.Detect("node", "tcp:example.com:443", "node|42") {
		t.Fatal("rules not removed")
	}
	m.UpdateRule("node", []api.DetectRule{{ID: -1, Pattern: regexp.MustCompile("example")}})
	if !m.Detect("node", "tcp:example.com:443", "node|42") {
		t.Fatal("local rule ignored")
	}
	rows, _ = m.GetDetectResult("node")
	if len(*rows) != 0 {
		t.Fatal("local rule uploaded")
	}
}

func TestLegacyRuleDeduplicatesDifferentDestinations(t *testing.T) {
	m := New()
	m.UpdateRule("node", []api.DetectRule{{ID: 1, Pattern: regexp.MustCompile("example")}})
	m.Detect("node", "tcp:a.example.com:443", "node|42")
	m.Detect("node", "tcp:b.example.com:443", "node|42")
	rows, _ := m.GetDetectResult("node")
	if len(*rows) != 1 {
		t.Fatal("legacy per-interval deduplication changed")
	}
}
