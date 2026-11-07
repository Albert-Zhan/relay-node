package api

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

// DecodeUserArray distinguishes an explicit empty array (revoke all users)
// from absent/null/invalid data (retain the last successfully applied users).
func DecodeUserArray(data []byte, target any) error {
	var rows []jsontext.Value
	if err := json.Unmarshal(data, &rows); err != nil {
		return fmt.Errorf("decode user array: %w", err)
	}
	if rows == nil {
		return fmt.Errorf("panel users must be an array")
	}
	for i, row := range rows {
		row = bytes.TrimSpace(row)
		if len(row) == 0 || row[0] != '{' {
			return fmt.Errorf("user entry %d must be an object", i)
		}
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode user records: %w", err)
	}
	return nil
}
