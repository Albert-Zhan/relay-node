package api

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/Albert-Zhan/relay-node/common/audit"
)

// ReadLocalRules validates the entire file before returning any rules.
func ReadLocalRules(path string) ([]DetectRule, error) {
	rules := make([]DetectRule, 0)
	if path == "" {
		return rules, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open rule file: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if len(text) > audit.MaxValue || len(rules) >= audit.MaxRules {
			return nil, fmt.Errorf("rule file exceeds limits at line %d", line)
		}
		pattern, err := regexp.Compile(text)
		if err != nil {
			return nil, fmt.Errorf("rule file line %d: %w", line, err)
		}
		rules = append(rules, DetectRule{ID: -1, Pattern: pattern})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read rule file: %w", err)
	}
	return rules, nil
}
