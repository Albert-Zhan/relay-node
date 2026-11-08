package config

import (
	"fmt"
	"github.com/spf13/pflag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const testDSN = "panel:secret@tcp(127.0.0.1:1)/panel_admin?parseTime=true"

func cleanEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range keys {
		name := "PANEL_" + strings.ToUpper(key)
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
}
func requiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("PANEL_MASTER_KEY", strings.Repeat("ab", 32))
	t.Setenv("PANEL_MYSQL_DSN", testDSN)
	t.Setenv("PANEL_REDIS_URL", "redis://127.0.0.1:1/0")
}
func writeConfig(t *testing.T, name, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func yamlConfig(extra string) string {
	return fmt.Sprintf("master_key: %q\nmysql_dsn: %q\nredis_url: redis://127.0.0.1:1/0\n", strings.Repeat("ab", 32), testDSN) + extra
}
func TestConfigSourcePrecedenceAndIndependentLoads(t *testing.T) {
	cleanEnvironment(t)
	path := writeConfig(t, "panel.yaml", yamlConfig("listen: 127.0.0.1:8001\npublic_url: https://file.example.test\ntrusted_proxies: [127.0.0.1, '::1']\n"))
	c, err := Load(Options{File: path})
	if err != nil || !c.SecureCookie || len(c.MasterKey) != 32 || len(c.TrustedProxies) != 2 {
		t.Fatal("file config", err)
	}
	t.Setenv("PANEL_LISTEN", "127.0.0.1:8002")
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.String("listen", "127.0.0.1:9999", "")
	c, err = Load(Options{File: path, Flags: flags})
	if err != nil || c.Listen != "127.0.0.1:8002" {
		t.Fatal("unchanged flag replaced env", err)
	}
	if err = flags.Set("listen", "127.0.0.1:8003"); err != nil {
		t.Fatal(err)
	}
	c, err = Load(Options{File: path, Flags: flags})
	if err != nil || c.Listen != "127.0.0.1:8003" {
		t.Fatal("flag precedence", err)
	}
	t.Setenv("PANEL_LISTEN", "127.0.0.1:8004")
	c, err = Load(Options{File: path})
	if err != nil || c.Listen != "127.0.0.1:8004" {
		t.Fatal("global Viper state leaked", err)
	}
	if _, set := os.LookupEnv("PANEL_PUBLIC_URL"); set {
		t.Fatal("file values exported into process environment")
	}
}
func TestDefaultFileAndExplicitMissingFile(t *testing.T) {
	cleanEnvironment(t)
	requiredEnv(t)
	t.Chdir(t.TempDir())
	if _, err := Load(Options{}); err != nil {
		t.Fatal("environment-only startup", err)
	}
	if _, err := Load(Options{File: "missing.env"}); err == nil {
		t.Fatal("explicit missing file ignored")
	}
	if err := os.WriteFile(".env", []byte("PANEL_LISTEN=127.0.0.1:8123\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(Options{})
	if err != nil || c.Listen != "127.0.0.1:8123" {
		t.Fatal("default .env not loaded", err)
	}
}
func TestEnvLiteralsAndComposeKeys(t *testing.T) {
	cleanEnvironment(t)
	literal := "literal$VARIABLE${VARIABLE}$(echo bad)`echo bad`"
	t.Setenv("VARIABLE", "must-not-be-expanded")
	path := writeConfig(t, "panel.env", fmt.Sprintf("PANEL_MASTER_KEY=%q\nPANEL_MYSQL_DSN=%q\nPANEL_REDIS_URL=redis://127.0.0.1:1\nPANEL_ADMIN_PASSWORD=%q\nPANEL_TRUSTED_PROXIES=127.0.0.1, ::1,192.0.2.0/24\nPANEL_DB_PASSWORD=compose-only\nMYSQL_ROOT_PASSWORD=compose-only\nOTHER_KEY=ignored\n", strings.Repeat("ab", 32), testDSN, literal))
	c, err := Load(Options{File: path})
	if err != nil || c.AdminPassword != literal || !reflect.DeepEqual(c.TrustedProxies, []string{"127.0.0.1", "::1", "192.0.2.0/24"}) {
		t.Fatal("literal env compatibility", err)
	}
	if _, set := os.LookupEnv("PANEL_ADMIN_PASSWORD"); set {
		t.Fatal("modified process environment")
	}
	t.Setenv("PANEL_ADMIN_PASSWORD", "")
	c, err = Load(Options{File: path})
	if err != nil || c.AdminPassword != "" {
		t.Fatal("empty environment override", err)
	}
	t.Setenv("PANEL_MASTER_KEY", "")
	if _, err = Load(Options{File: path}); err == nil {
		t.Fatal("empty required secret fell back to disk")
	}
}
func TestMalformedConfigurationIsRejectedWithoutSecrets(t *testing.T) {
	cleanEnvironment(t)
	requiredEnv(t)
	for name, data := range map[string]string{
		"unknown.yaml":     yamlConfig("redis_urll: must-not-appear\n"),
		"type.yaml":        yamlConfig("web_dir: [must-not-appear]\n"),
		"bool.yaml":        yamlConfig("redis_prefix: true\n"),
		"broken.yaml":      "master_key: [must-not-appear\n",
		"broken.env":       "PANEL_MASTER_KEY=\"must-not-appear\n",
		"duplicate.env":    "PANEL_LISTEN=127.0.0.1:8001\nPANEL_LISTEN=127.0.0.1:8002\n",
		"bad-key.env":      "not an assignment must-not-appear\n",
		"unsupported.json": "{\"secret\":\"must-not-appear\"}",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(Options{File: writeConfig(t, name, data)})
			if err == nil || strings.Contains(err.Error(), "must-not-appear") {
				t.Fatal("accepted invalid config or disclosed contents", err)
			}
		})
	}
	path := writeConfig(t, "large.env", strings.Repeat("a", (1<<20)+1))
	if _, err := Load(Options{File: path}); err == nil {
		t.Fatal("oversized file accepted")
	}
}
func TestConfigurationValidation(t *testing.T) {
	cleanEnvironment(t)
	requiredEnv(t)
	t.Chdir(t.TempDir())
	for key, bad := range map[string][]string{
		"PANEL_LISTEN":          {"8080", "127.0.0.1:0", "127.0.0.1:65536"},
		"PANEL_PUBLIC_URL":      {"https://example.com/path", "https://u:p@example.com", "file:///tmp/test", "http://example.com?q=1"},
		"PANEL_MYSQL_DSN":       {"bad-dsn", "root@tcp(127.0.0.1:1)/"},
		"PANEL_REDIS_URL":       {"https://example.test", "redis://127.0.0.1:bad"},
		"PANEL_TRUSTED_PROXIES": {"invalid-proxy"}, "PANEL_ADMIN_PASSWORD": {"short"},
	} {
		for _, value := range bad {
			t.Run(key+value, func(t *testing.T) {
				t.Setenv(key, value)
				if _, err := Load(Options{}); err == nil {
					t.Fatal("invalid setting accepted", key)
				}
			})
		}
	}
}

func TestMerchantAndMailConfiguration(t *testing.T) {
	cleanEnvironment(t)
	requiredEnv(t)
	t.Setenv("PANEL_SMTP_ADDRESS", "smtp.example.com:587")
	t.Setenv("PANEL_SMTP_FROM", "Panel <panel@example.com>")
	t.Setenv("PANEL_CRYPTOMUS_MERCHANT", "test-merchant")
	t.Setenv("PANEL_CRYPTOMUS_KEY", "test-payment-key")
	c, err := Load(Options{File: writeConfig(t, "optional.env", "")})
	if err != nil || c.Mail.TLS != "starttls" || c.Cryptomus.Key != "test-payment-key" {
		t.Fatal(c.Mail.TLS, err)
	}
	t.Setenv("PANEL_SMTP_TLS", "plain")
	if _, err = Load(Options{File: writeConfig(t, "optional.env", "")}); err == nil {
		t.Fatal("plaintext SMTP accepted")
	}
	t.Setenv("PANEL_SMTP_TLS", "tls")
	t.Setenv("PANEL_CRYPTOMUS_KEY", "")
	if _, err = Load(Options{File: writeConfig(t, "optional.env", "")}); err == nil {
		t.Fatal("partial merchant configuration accepted")
	}
}

func TestTelegramEnvironmentValidation(t *testing.T) {
	cleanEnvironment(t)
	requiredEnv(t)
	file := writeConfig(t, "panel.yaml", yamlConfig(""))
	t.Setenv("PANEL_TELEGRAM_TOKEN", "123456:abcdefghijklmnopqrstuvwx")
	if _, err := Load(Options{File: file}); err == nil {
		t.Fatal("partial Telegram configuration accepted")
	}
	t.Setenv("PANEL_TELEGRAM_USERNAME", "@panel_test_bot")
	t.Setenv("PANEL_TELEGRAM_WEBHOOK_SECRET", strings.Repeat("s", 40))
	c, err := Load(Options{File: file})
	if err != nil || c.Telegram.Username != "panel_test_bot" {
		t.Fatal(c.Telegram.Username, err)
	}
	for _, token := range []string{"99999999999999999999:abcdefghijklmnopqrstuvwx", "0:abcdefghijklmnopqrstuvwx", "123456:bad/path?key"} {
		t.Setenv("PANEL_TELEGRAM_TOKEN", token)
		if _, err = Load(Options{File: file}); err == nil {
			t.Fatal("invalid token accepted")
		}
	}
	t.Setenv("PANEL_TELEGRAM_TOKEN", "123456:abcdefghijklmnopqrstuvwx")
	t.Setenv("PANEL_TELEGRAM_WEBHOOK_SECRET", "not enough")
	if _, err = Load(Options{File: file}); err == nil {
		t.Fatal("weak webhook secret accepted")
	}
}

func TestOperationsRecipientsAndTurnstileSettings(t *testing.T) {
	cleanEnvironment(t)
	requiredEnv(t)
	p := writeConfig(t, "panel.yaml", yamlConfig(""))
	t.Setenv("PANEL_OPERATIONS_EMAILS", "one@example.com,two@example.com")
	t.Setenv("PANEL_TURNSTILE_SITE_KEY", "site-key")
	t.Setenv("PANEL_TURNSTILE_SECRET", "server-only-secret")
	c, err := Load(Options{File: p})
	if err != nil || len(c.OperationsEmails) != 2 || c.Captcha.SiteKey != "site-key" {
		t.Fatal(c.OperationsEmails, err)
	}
	t.Setenv("PANEL_OPERATIONS_EMAILS", "bad-email")
	if _, err = Load(Options{File: p}); err == nil {
		t.Fatal("invalid operational recipient")
	}
	t.Setenv("PANEL_OPERATIONS_EMAILS", "")
	t.Setenv("PANEL_TURNSTILE_SECRET", "")
	if _, err = Load(Options{File: p}); err == nil {
		t.Fatal("partial captcha settings")
	}
}
