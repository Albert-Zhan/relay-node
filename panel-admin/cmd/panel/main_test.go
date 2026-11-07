package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitEnvDoesNotOverwriteCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := initEnv(".env", io.Discard); err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(".env")
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(first), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			values[k] = strings.Trim(v, "\"")
		}
	}
	key, err := hex.DecodeString(values["PANEL_MASTER_KEY"])
	if err != nil || len(key) != 32 {
		t.Fatal("invalid generated master key")
	}
	if values["PANEL_DB_PASSWORD"] == values["PANEL_REDIS_PASSWORD"] || len(values["PANEL_ADMIN_PASSWORD"]) < 12 {
		t.Fatal("credentials not independently generated")
	}
	if !strings.Contains(values["PANEL_MYSQL_DSN"], values["PANEL_DB_PASSWORD"]) || !strings.Contains(values["PANEL_REDIS_URL"], values["PANEL_REDIS_PASSWORD"]) {
		t.Fatal("generated service credentials differ")
	}
	if err := initEnv(".env", io.Discard); err == nil {
		t.Fatal("overwrote existing credentials")
	}
	second, _ := os.ReadFile(".env")
	if !bytes.Equal(first, second) {
		t.Fatal("existing credentials changed")
	}
}

func commandConfig(t *testing.T) string {
	t.Helper()
	for _, key := range []string{"LISTEN", "PUBLIC_URL", "MYSQL_DSN", "REDIS_URL", "REDIS_PREFIX", "WEB_DIR", "ADMIN_NAME", "ADMIN_PASSWORD", "MASTER_KEY", "TRUSTED_PROXIES"} {
		t.Setenv("PANEL_"+key, "")
		os.Unsetenv("PANEL_" + key)
	}
	path := filepath.Join(t.TempDir(), "panel.yaml")
	data := fmt.Sprintf("master_key: %q\nmysql_dsn: panel:secret@tcp(127.0.0.1:1)/panel_admin\nredis_url: redis://127.0.0.1:1/0\n", strings.Repeat("ab", 32))
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestCommandRoutingAndOfflineChecks(t *testing.T) {
	path := commandConfig(t)
	for _, args := range [][]string{{"--help"}, {"serve", "--help"}, {"version"}, {"--version"}, {"config", "--help"}, {"config", "check", "--config", path}} {
		var out bytes.Buffer
		cmd := newRootCommand(func(context.Context, config.Config) error { t.Fatal("diagnostic command started the app"); return nil })
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if out.Len() == 0 {
			t.Fatal("missing command output")
		}
	}
	for _, args := range [][]string{{"unknown"}, {"serve", "extra"}, {"serve", "--unknown"}, {"init-env", "extra"}, {"version", "extra"}, {"config", "check", "extra"}, {"config", "check", "-c", filepath.Join(t.TempDir(), "missing.yaml")}} {
		cmd := newRootCommand(func(context.Context, config.Config) error { t.Fatal("invalid arguments started the app"); return nil })
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err == nil {
			t.Fatalf("accepted invalid command %v", args)
		}
	}
}
func TestDefaultAndExplicitServeShareValidatedConfigurationAndContext(t *testing.T) {
	path := commandConfig(t)
	t.Setenv("PANEL_LISTEN", "127.0.0.1:8001")
	for _, args := range [][]string{{"--config", path, "--listen", "127.0.0.1:8002"}, {"serve", "--config", path, "--listen", "127.0.0.1:8002"}} {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var called bool
		cmd := newRootCommand(func(got context.Context, cfg config.Config) error {
			called = true
			if got != ctx || cfg.Listen != "127.0.0.1:8002" {
				t.Fatalf("wrong server context or config: %s", cfg.Listen)
			}
			return nil
		})
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(ctx); err != nil || !called {
			t.Fatal("serve routing", err)
		}
	}
}
func TestConfigCheckDoesNotPrintSecretValues(t *testing.T) {
	commandConfig(t)
	path := filepath.Join(t.TempDir(), "panel.yaml")
	secret := "secret-must-not-appear"
	if err := os.WriteFile(path, []byte("master_key: "+secret+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd := newRootCommand(func(context.Context, config.Config) error { t.Fatal("check started server"); return nil })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"config", "check", "-c", path})
	err := cmd.Execute()
	if err == nil || strings.Contains(err.Error()+out.String(), secret) {
		t.Fatal("configuration error disclosed secret")
	}
}
func TestInitEnvCommandWritesOnlyRequestedFile(t *testing.T) {
	t.Chdir(t.TempDir())
	var output bytes.Buffer
	cmd := newRootCommand(func(context.Context, config.Config) error { t.Fatal("init started server"); return nil })
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"init-env", "--output", "private.env"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("private.env")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "PANEL_MASTER_KEY=") {
		t.Fatal("credentials printed")
	}
	info, _ := os.Stat("private.env")
	if info.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
	if _, err = os.Stat(".env"); !os.IsNotExist(err) {
		t.Fatal("wrote unexpected default file")
	}
	commandConfig(t)
	if _, err = config.Load(config.Options{File: "private.env"}); err != nil {
		t.Fatal(err)
	}
	if err := initEnv("private.env", io.Discard); err == nil {
		t.Fatal("overwrote credentials")
	}
	now, _ := os.ReadFile("private.env")
	if !bytes.Equal(data, now) {
		t.Fatal("credentials changed")
	}
}
