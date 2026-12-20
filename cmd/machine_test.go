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
	base := "ApiHost: https://node.example.org\nMachineID: 7\nMachineToken: '" + strings.Repeat("a", 64) + "'\nWebSocket: false\n"
	write(base)
	cfg, err := readConfig(file)
	if err != nil || cfg.Machine == nil || cfg.Machine.ApiConfig.MachineID != 7 || cfg.WebSocket == nil || *cfg.WebSocket {
		t.Fatal("machine config", err)
	}
	for _, extra := range []string{"ApiKey: legacy", "NodeID: 4", "ConnectionLimits: {MaxUserRate: 10}"} {
		write(base + extra + "\n")
		if _, err = readConfig(file); err == nil {
			t.Fatal("mixed identity or local limits accepted")
		}
	}
	write("ApiHost: https://node.example.org\nNodeID: 3\nApiKey: example\nWebSocket: true\nConnectionLimits: {MaxUserRate: 5, MaxUDPSessions: 10}\n")
	cfg, err = readConfig(file)
	if err != nil || cfg.ConnectionLimits.MaxUserRate != 5 || cfg.ConnectionLimits.MaxUDPSessions != 10 || !cfg.NodesConfig[0].ControllerConfig.PushEnabled {
		t.Fatal("static limits or push", err)
	}
}
