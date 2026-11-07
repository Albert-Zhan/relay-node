package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadConfigDefaultsNestedOptionsAndFreshReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	const base = `Nodes:
  - PanelType: NewV2board
    ApiConfig:
      ApiHost: https://example.invalid
      ApiKey: test-key
      NodeID: 7
      NodeType: Vless
    ControllerConfig:
      ListenIP: 127.0.0.1
      AutoSpeedLimitConfig:
        Limit: 10
        LimitSpeed: 2
        LimitDuration: 5
      GlobalDeviceLimitConfig:
        Enable: true
        RedisAddr: localhost:6379
        Timeout: 2
        Expiry: 60
`
	if err := os.WriteFile(path, []byte(base), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	node := cfg.NodesConfig[0]
	if node.ApiConfig.NodeID != 7 || node.ControllerConfig.UpdatePeriodic != 60 || node.ControllerConfig.ListenIP != "127.0.0.1" || node.ControllerConfig.AutoSpeedLimitConfig.LimitSpeed != 2 || node.ControllerConfig.GlobalDeviceLimitConfig.Expiry != 60 {
		t.Fatal("nested values or defaults changed")
	}
	// Each reload starts with a fresh config; removed options must disappear.
	next := strings.Split(base, "      AutoSpeedLimitConfig:")[0]
	if err := os.WriteFile(path, []byte(next), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NodesConfig[0].ControllerConfig.AutoSpeedLimitConfig != nil || cfg.NodesConfig[0].ControllerConfig.GlobalDeviceLimitConfig != nil {
		t.Fatal("removed options survived reload")
	}
	if err := os.WriteFile(path, []byte(next+"      MisspelledOption: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfig(path); err == nil {
		t.Fatal("unknown option accepted")
	}
}
