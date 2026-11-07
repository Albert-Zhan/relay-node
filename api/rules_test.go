package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLocalRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(path, []byte("# comment\n\nexample\\.com\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rules, err := ReadLocalRules(path)
	if err != nil || len(rules) != 1 || !rules[0].Pattern.MatchString("example.com") {
		t.Fatalf("%v %v", rules, err)
	}
	if err := os.WriteFile(path, []byte("valid\n[\n"), 0600); err != nil {
		t.Fatal(err)
	}
	rules, err = ReadLocalRules(path)
	if err == nil || rules != nil {
		t.Fatal("partially valid rules returned")
	}
}

func TestDecodeUserArrayRejectsInvalidShapes(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", "[null]", "[1]", `[{"id":"wrong"}]`} {
		var users []struct {
			ID int `json:"id"`
		}
		if err := DecodeUserArray([]byte(raw), &users); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	var users []struct {
		ID int `json:"id"`
	}
	if err := DecodeUserArray([]byte("[]"), &users); err != nil || users == nil {
		t.Fatalf("valid empty array: %v", err)
	}
}
