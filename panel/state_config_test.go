package panel

import (
	"os"
	"path/filepath"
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
