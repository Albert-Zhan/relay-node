package main

import (
	"bytes"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestInitEnvDoesNotOverwriteCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := initEnv(); err != nil {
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
	if err := initEnv(); err == nil {
		t.Fatal("overwrote existing credentials")
	}
	second, _ := os.ReadFile(".env")
	if !bytes.Equal(first, second) {
		t.Fatal("existing credentials changed")
	}
}
