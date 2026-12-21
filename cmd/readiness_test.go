package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadinessRecord(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		r, n int
		want string
	}{{1, 2, "34 1 2\n"}, {0, -1, "34 0 -1\n"}, {0, 0, "34 0 0\n"}} {
		if err := writeReadiness(dir, 34, tc.r, tc.n); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, "ready"))
		if err != nil || string(b) != tc.want {
			t.Fatal(string(b), err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal("leaked temporary files")
	}
}
