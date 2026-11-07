package rule

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/XrayR-project/XrayR/api"
)

type Manager struct {
	mu      sync.Mutex
	rules   map[string][]api.DetectRule
	results map[string]map[api.DetectResult]bool
}

func New() *Manager {
	return &Manager{rules: make(map[string][]api.DetectRule), results: make(map[string]map[api.DetectResult]bool)}
}

func (m *Manager) UpdateRule(tag string, rules []api.DetectRule) error {
	for _, rule := range rules {
		if rule.Pattern == nil {
			return fmt.Errorf("rule %d has no pattern", rule.ID)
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
	results := make([]api.DetectResult, 0, len(m.results[tag]))
	for result := range m.results[tag] {
		results = append(results, result)
	}
	delete(m.results, tag)
	return &results, nil
}

func (m *Manager) Detect(tag, destination, email string) bool {
	m.mu.Lock()
	rules := m.rules[tag]
	m.mu.Unlock()
	for _, rule := range rules {
		if !rule.Pattern.MatchString(destination) {
			continue
		}
		if rule.ID >= 0 {
			_, suffix, _ := strings.Cut(email, "|")
			if i := strings.LastIndexByte(suffix, '|'); i >= 0 {
				suffix = suffix[i+1:]
			}
			if uid, err := strconv.Atoi(suffix); err == nil {
				m.mu.Lock()
				if m.results[tag] == nil {
					m.results[tag] = make(map[api.DetectResult]bool)
				}
				m.results[tag][api.DetectResult{UID: uid, RuleID: rule.ID}] = true
				m.mu.Unlock()
			}
		}
		return true
	}
	return false
}
