package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// literalEnvCodec preserves the existing .env format: no $ expansion, shell
// execution or os.Setenv. Viper's default dotenv codec expands environment values.
type literalEnvCodec struct{}

func (literalEnvCodec) Encode(map[string]any) ([]byte, error) {
	return nil, errors.New("environment configuration is read-only")
}
func (literalEnvCodec) Decode(data []byte, target map[string]any) error {
	fields := make(map[string]string, len(keys))
	for _, key := range keys {
		fields["PANEL_"+strings.ToUpper(key)] = key
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !found || !validEnvKey(key) {
			return fmt.Errorf("invalid environment assignment on line %d", lineNumber)
		}
		if strings.HasPrefix(value, "\"") {
			decoded, err := strconv.Unquote(value)
			if err != nil {
				return fmt.Errorf("invalid quoted environment value on line %d", lineNumber)
			}
			value = decoded
		}
		// Compose and unrelated keys may coexist in .env, as in generated files.
		if field, ok := fields[key]; ok {
			if _, exists := target[field]; exists {
				return fmt.Errorf("duplicate environment assignment on line %d", lineNumber)
			}
			target[field] = value
		}
	}
	if scanner.Err() != nil {
		return errors.New("environment line is too long or cannot be read")
	}
	return nil
}
func validEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i, c := range key {
		if c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}
