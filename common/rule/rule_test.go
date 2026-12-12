package rule

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
)

func TestMixedRulesShareNormalizedTargetAndKeepAllMatches(t *testing.T) {
	m := New()
	var rules []api.DetectRule
	for i, kind := range []string{"ip", "domain", "domain_suffix", "regex"} {
		value := "例子.中国"
		if kind == "ip" {
			value = "192.0.2.1"
		}
		if kind == "regex" {
			value = `:443$`
		}
		matcher, err := audit.Compile(kind, value, "log")
		if err != nil {
			t.Fatal(err)
		}
		rules = append(rules, api.DetectRule{ID: i + 1, Matcher: matcher, Action: "log"})
	}
	if err := m.UpdateRule("node", rules); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"tcp:例子.中国:443", "tcp:xn--fsqu00a.xn--fiqs8s:443"} {
		if m.Detect("node", target, "node|1") {
			t.Fatal("log rule blocked")
		}
		rows, _ := m.GetDetectResult("node")
		if len(*rows) != 3 {
			t.Fatalf("normalized domain/regex matches lost: %+v", *rows)
		}
	}
	m.Detect("node", "tcp:[::ffff:192.0.2.1]:443", "node|1")
	rows, _ := m.GetDetectResult("node")
	if len(*rows) != 2 {
		t.Fatalf("IP/regex matches lost: %+v", *rows)
	}
}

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

func TestOmittedHitsCountedAndBlockingUnaffected(t *testing.T) {
	m := New()
	m.UpdateRule("node", []api.DetectRule{{ID: 1, Pattern: regexp.MustCompile(".*"), Action: "block"}})
	for i := 0; i < 4096; i++ {
		if !m.Detect("node", fmt.Sprintf("tcp:h%d.example:443", i), "node|42") {
			t.Fatal("block ignored")
		}
	}
	if !m.Detect("node", "tcp:overflow.example:443", "node|42") {
		t.Fatal("capacity disabled enforcement")
	}
	if !m.Detect("node", "tcp:"+strings.Repeat("a", 600)+":443", "node|42") {
		t.Fatal("oversized target disabled enforcement")
	}
	if m.Dropped("node") != 2 {
		t.Fatal(m.Dropped("node"))
	}
	count, hits := m.Buffered("node")
	if count != 4096 || hits != 4096 {
		t.Fatal(count, hits)
	}
	m.GetDetectResult("node")
	if m.Dropped("node") != 2 {
		t.Fatal("drain reset drop counter")
	}
	if err := m.UpdateRule("node", nil); err != nil || m.Dropped("node") != 2 {
		t.Fatal("replacing rules reset the stable node's drop count", err)
	}
}

func TestFastPersistencePreservesLegacyInterval(t *testing.T) {
	m := New()
	m.UpdateRule("node", []api.DetectRule{{ID: 1, Pattern: regexp.MustCompile("example")}, {ID: 2, Pattern: regexp.MustCompile("example"), Action: "log"}})
	for range 3 {
		m.Detect("node", "tcp:example.com:443", "node|42")
		rows, _ := m.GetDetectResultMode("node", false)
		if len(*rows) != 1 || (*rows)[0].RuleID != 2 {
			t.Fatal("fast persistence drained legacy interval", rows)
		}
	}
	rows, _ := m.GetDetectResult("node")
	if len(*rows) != 1 || (*rows)[0].RuleID != 1 || (*rows)[0].Count != 3 {
		t.Fatal(rows)
	}
}

func (m *Manager) Detect(tag, destination, email string) bool {
	return m.DetectConnection(tag, destination, destination, email, "")
}

func (m *Manager) GetDetectResult(tag string) (*[]api.DetectResult, error) {
	return m.GetDetectResultMode(tag, true)
}
