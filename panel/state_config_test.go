package panel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateDirectoryResolutionAndOfflineCheck(t *testing.T) {
	dir := t.TempDir()
	f := &FileConfig{Connection: Connection{APIHost: "https://panel.example.test", Key: "test", NodeID: 1}}
	t.Setenv("RELAY_NODE_STATE_DIR", "")
	cfg, err := f.RuntimeConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StateDir != filepath.Join(dir, "data") || cfg.TrafficQueueLimitMiB != 256 {
		t.Fatal("state defaults", cfg.StateDir, cfg.TrafficQueueLimitMiB)
	}
	if err = Check(cfg); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(cfg.StateDir); !os.IsNotExist(err) {
		t.Fatal("offline check created or opened persistent state")
	}
	t.Setenv("RELAY_NODE_STATE_DIR", filepath.Join(dir, "service-state"))
	cfg, err = f.RuntimeConfig(dir)
	if err != nil || cfg.StateDir != filepath.Join(dir, "service-state") {
		t.Fatal(cfg, err)
	}
	f.StateDir = "custom"
	cfg, err = f.RuntimeConfig(dir)
	if err != nil || cfg.StateDir != filepath.Join(dir, "custom") {
		t.Fatal(cfg, err)
	}
}

func TestCheckLocalRuleAndInboundErrors(t *testing.T) {
	dir := t.TempDir()
	cfg := runtimeConfig("https://panel.example.test")
	path := filepath.Join(dir, "rules.txt")
	cfg.NodesConfig[0].ApiConfig.RuleListPath = path
	if err := Check(cfg); err == nil {
		t.Error("missing rule list accepted")
	}
	if err := os.WriteFile(path, []byte("[private-pattern"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Check(cfg); err == nil || strings.Contains(err.Error(), "private-pattern") {
		t.Errorf("invalid local regex needs a safe diagnostic, got %v", err)
	}
	node := cfg.NodesConfig[0]
	node.ControllerConfig.DisableGetRule = true
	if err := Check(cfg); err != nil {
		t.Fatal("disabled local rules blocked offline check:", err)
	}
	node.ControllerConfig.DisableGetRule = false
	node.ApiConfig.RuleListPath = ""
	cfg.InboundConfigPath = filepath.Join(dir, "in.json")
	cfg.OutboundConfigPath = filepath.Join(dir, "out.json")
	for _, malformed := range []bool{false, true} {
		if malformed {
			if err := os.WriteFile(cfg.InboundConfigPath, []byte("{"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := Check(cfg); err == nil || !strings.Contains(err.Error(), cfg.InboundConfigPath) || strings.Contains(err.Error(), cfg.OutboundConfigPath) {
			t.Errorf("wrong file in inbound diagnostic: %v", err)
		}
	}
}
