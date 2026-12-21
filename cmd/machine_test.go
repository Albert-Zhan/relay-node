package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMachineFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	base := "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://node.example.org\nMachineID: 7\nMachineToken: '" + strings.Repeat("a", 64) + "'\nWebSocket: false\n"
	write(base)
	cfg, err := readConfig(file)
	if err != nil || cfg.Machine == nil || cfg.Machine.ApiConfig.MachineID != 7 || cfg.WebSocket == nil || *cfg.WebSocket {
		t.Fatal("machine config", err)
	}
	for _, extra := range []string{"Backend: {DisableUploadTraffic: true}", "Backend: {DisableGetRule: true}", "ApiKey: legacy", "NodeID: 4", "ConnectionLimits: {MaxUserRate: 10}"} {
		write(base + extra + "\n")
		if _, err = readConfig(file); err == nil {
			t.Fatal("mixed identity or local limits accepted")
		}
	}
}
