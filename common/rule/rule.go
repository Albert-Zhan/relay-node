package rule

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/audit"
	"github.com/google/uuid"
)

type resultKey struct {
	uid, rule           int
	destination, action string
}
type Manager struct {
	mu      sync.Mutex
	rules   map[string][]api.DetectRule
	results map[string]map[resultKey]api.DetectResult
}

func New() *Manager {
	return &Manager{rules: map[string][]api.DetectRule{}, results: map[string]map[resultKey]api.DetectResult{}}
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
}
func (m *Manager) GetDetectResult(tag string) (*[]api.DetectResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := make([]api.DetectResult, 0, len(m.results[tag]))
	for _, r := range m.results[tag] {
		rows = append(rows, r)
	}
	delete(m.results, tag)
	return &rows, nil
}
func (m *Manager) Detect(tag, destination, email string) bool {
	m.mu.Lock()
	rules := m.rules[tag]
	m.mu.Unlock()
	blocked := false
	for _, r := range rules {
		matches := false
		if r.Matcher != nil {
			matches = r.Matcher.Match(destination)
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
		if len(destination) > 512 {
			continue
		}
		keyDestination := destination
		// Preserve legacy SSPanel's one record per user/rule per interval.
		// Structured extensions retain destination-specific aggregation.
		if r.Matcher == nil && r.Action == "" {
			keyDestination = ""
		}
		key := resultKey{uid, r.ID, keyDestination, action}
		now := time.Now().Unix()
		m.mu.Lock()
		if m.results[tag] == nil {
			m.results[tag] = map[resultKey]api.DetectResult{}
		}
		value, exists := m.results[tag][key]
		if exists || len(m.results[tag]) < 4096 {
			if !exists {
				value = api.DetectResult{UID: uid, RuleID: r.ID, EventID: uuid.NewString(), Destination: destination, Action: action, FirstSeen: now}
			}
			if value.Count < 1_000_000_000 {
				value.Count++
			}
			value.LastSeen = now
			m.results[tag][key] = value
		}
		m.mu.Unlock()
	}
	return blocked
}
