package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	t.Setenv("PANEL_MASTER_KEY", strings.Repeat("ab", 32))
	t.Setenv("PANEL_MYSQL_DSN", "test")
	t.Setenv("PANEL_REDIS_URL", "redis://127.0.0.1:6379")
	t.Setenv("PANEL_PUBLIC_URL", "https://panel.example.com")
	c, err := Load()
	if err != nil || !c.SecureCookie || len(c.MasterKey) != 32 {
		t.Fatal(c, err)
	}
	for _, url := range []string{"https://example.com/path", "https://u:p@example.com", "file:///tmp/test", "http://example.com?q=1"} {
		t.Setenv("PANEL_PUBLIC_URL", url)
		if _, err := Load(); err == nil {
			t.Fatal(url)
		}
	}
}
func TestEnvNeverExecutesOrOverrides(t *testing.T) {
	p := filepath.Join(t.TempDir(), "env")
	t.Setenv("PANEL_TEST_PRECEDENCE", "current")
	t.Setenv("PANEL_TEST_LITERAL", "")
	os.Unsetenv("PANEL_TEST_LITERAL")
	if err := os.WriteFile(p, []byte("PANEL_TEST_PRECEDENCE=old\nPANEL_TEST_LITERAL=\"$(echo bad)`echo bad`\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := LoadEnv(p); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PANEL_TEST_PRECEDENCE") != "current" || os.Getenv("PANEL_TEST_LITERAL") != "$(echo bad)`echo bad`" {
		t.Fatal("env interpreted or overridden")
	}
}
