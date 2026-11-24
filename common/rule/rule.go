package rule

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
)

type resultKey struct {
	uid, rule                   int
	destination, action, reason string
	legacy                      bool
}
type Manager struct {
	mu      sync.Mutex
	rules   map[string][]api.DetectRule
	results map[string]map[resultKey]api.DetectResult
	dropped map[string]int64
}

func New() *Manager {
	return &Manager{dropped: map[string]int64{}, rules: map[string][]api.DetectRule{}, results: map[string]map[resultKey]api.DetectResult{}}
}
func (m *Manager) UpdateRule(tag string, rules []api.DetectRule) error {
	if len(rules) > audit.MaxRules {
		return fmt.Errorf("too many rules")
	}
	for _, r := range rules {
		if r.Matcher == nil && (r.Pattern == nil || strings.TrimSpace(r.Pattern.String()) == "" || len(r.Pattern.String()) > audit.MaxValue) {
			return fmt.Errorf("rule %d has invalid pattern", r.ID)
		}
		if r.Action != "" && r.Action != "block" && r.Action != "log" {
			return fmt.Errorf("rule %d has invalid action", r.ID)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rules[tag] = append([]api.DetectRule{}, rules...)
	return nil
}
func (m *Manager) Delete(tag string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rules, tag)
	delete(m.results, tag)
	delete(m.dropped, tag)
}
func (m *Manager) GetDetectResult(tag string) (*[]api.DetectResult, error) {
	return m.GetDetectResultMode(tag, true)
}

// Fast persistence leaves legacy per-interval groups intact until report time.
func (m *Manager) GetDetectResultMode(tag string, includeLegacy bool) (*[]api.DetectResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := make([]api.DetectResult, 0, len(m.results[tag]))
	for key, r := range m.results[tag] {
		if key.legacy && !includeLegacy {
			continue
		}
		rows = append(rows, r)
		delete(m.results[tag], key)
	}
	if len(m.results[tag]) == 0 {
		delete(m.results, tag)
	}
	return &rows, nil
}

func (m *Manager) Detect(tag, destination, email string) bool {
	return m.DetectConnection(tag, destination, destination, email, "")
}

// DetectConnection receives both routing and original targets after core sniffing.
func (m *Manager) DetectConnection(tag, destination, original, email, protocol string) bool {
	m.mu.Lock()
	rules := m.rules[tag]
	m.mu.Unlock()
	blocked := false
	target := audit.NewTarget(destination)
	for _, r := range rules {
		matches := false
		reason, matchedDestination := "", destination
		if r.Matcher != nil && r.Matcher.Kind == "protocol" {
			matches, reason = r.Matcher.MatchProtocol(destination, protocol)
			if !matches && original != destination {
				matches, reason = r.Matcher.MatchProtocol(original, protocol)
				matchedDestination = original
			}
		} else if r.Matcher != nil {
			matches = r.Matcher.MatchTarget(&target)
		} else if r.Pattern != nil {
			matches = r.Pattern.MatchString(destination)
		}
		if !matches {
			continue
		}
		action := r.Action
		if action == "" {
			action = "block"
		}
		blocked = blocked || action == "block"
		if r.ID < 0 {
			continue
		}
		_, suffix, ok := strings.Cut(email, "|")
		if !ok {
			continue
		}
		if i := strings.LastIndexByte(suffix, '|'); i >= 0 {
			suffix = suffix[i+1:]
		}
		uid, err := strconv.Atoi(suffix)
		if err != nil || uid <= 0 {
			continue
		}
		if len(matchedDestination) > 512 {
			m.mu.Lock()
			m.drop(tag, 1)
			m.mu.Unlock()
			continue
		}
		keyDestination := matchedDestination
		// Preserve legacy SSPanel's one record per user/rule per interval.
		// Structured extensions retain destination-specific aggregation.
		if r.Matcher == nil && r.Action == "" {
			keyDestination = ""
		}
		key := resultKey{uid, r.ID, keyDestination, action, reason, r.Matcher == nil && r.Action == ""}
		now := time.Now().Unix()
		m.mu.Lock()
		if m.results[tag] == nil {
			m.results[tag] = map[resultKey]api.DetectResult{}
		}
		value, exists := m.results[tag][key]
		if exists || len(m.results[tag]) < 4096 {
			if !exists {
				value = api.DetectResult{UID: uid, RuleID: r.ID, EventID: uuid.NewV4().String(), Destination: matchedDestination, Action: action, MatchReason: reason, FirstSeen: now}
			}
			if value.Count < 1_000_000_000 {
				value.Count++
			} else {
				m.drop(tag, 1)
			}
			value.LastSeen = now
			m.results[tag][key] = value
		} else {
			m.drop(tag, 1)
		}
		m.mu.Unlock()
	}
	return blocked
}

// drop is called with mu held. Counters describe omitted match records/hits.
func (m *Manager) drop(tag string, n int64) {
	const max = int64(1<<63 - 1)
	if n > max-m.dropped[tag] {
		m.dropped[tag] = max
	} else {
		m.dropped[tag] += n
	}
}
func (m *Manager) Dropped(tag string) int64 { m.mu.Lock(); defer m.mu.Unlock(); return m.dropped[tag] }
func (m *Manager) Buffered(tag string) (int64, int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var hits int64
	for _, r := range m.results[tag] {
		hits += r.Count
	}
	return int64(len(m.results[tag])), hits
}
