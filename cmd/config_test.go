package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/panel"
)

func TestReadConfigDefaultsNestedOptionsAndFreshReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	const base = `LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA
ApiHost: https://example.invalid
MachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
MachineID: 7
Backend:
  ListenIP: 127.0.0.1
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
	node := cfg.Machine
	if node.ApiConfig.MachineID != 7 || node.ControllerConfig.UpdatePeriodic != 60 || node.ControllerConfig.ListenIP != "127.0.0.1" || node.ControllerConfig.GlobalDeviceLimitConfig.Expiry != 60 {
		t.Fatal("nested values or defaults changed")
	}
	// Each reload starts with a fresh config; removed options must disappear.
	next := strings.Split(base, "  GlobalDeviceLimitConfig:")[0]
	if err := os.WriteFile(path, []byte(next), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Machine.ControllerConfig.GlobalDeviceLimitConfig != nil {
		t.Fatal("removed options survived reload")
	}
	if err := os.WriteFile(path, []byte(next+"  MisspelledOption: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfig(path); err == nil {
		t.Fatal("unknown option accepted")
	}
}

func TestReadConfigConnectionDefaultsAndExplicitZeros(t *testing.T) {
	const base = "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://example.invalid\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nMachineID: 7\n"
	path := filepath.Join(t.TempDir(), "config.yml")
	for _, tc := range []struct {
		name, options string
		want          panel.ConnectionConfig
	}{
		{"omitted", "", panel.ConnectionConfig{Handshake: 4, ConnIdle: 30, UplinkOnly: 2, DownlinkOnly: 4, BufferSize: 64}},
		{"partial", "ConnectionConfig:\n  Handshake: 5\n", panel.ConnectionConfig{Handshake: 5, ConnIdle: 30, UplinkOnly: 2, DownlinkOnly: 4, BufferSize: 64}},
		{"explicit_zero", "ConnectionConfig:\n  Handshake: 0\n  ConnIdle: 0\n  UplinkOnly: 0\n  DownlinkOnly: 0\n  BufferSize: 0\n", panel.ConnectionConfig{}},
		{"reset_after_zero", "", panel.ConnectionConfig{Handshake: 4, ConnIdle: 30, UplinkOnly: 2, DownlinkOnly: 4, BufferSize: 64}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(base+tc.options+"Log:\n  AccessPath: access.log\nBackend:\n  DisableSniffing: false\n"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := readConfig(path)
			if err != nil {
				t.Fatal(err)
			}
			if *cfg.ConnectionConfig != tc.want {
				t.Fatalf("connection policy = %+v, want %+v", *cfg.ConnectionConfig, tc.want)
			}
			if cfg.LogConfig.Level != "warning" || cfg.LogConfig.AccessPath != filepath.Join(filepath.Dir(path), "access.log") || cfg.Machine.ControllerConfig.DisableSniffing {
				t.Fatal("partial log configuration or explicit false changed")
			}
		})
	}
}

func TestReadConfigRejectsRemovedAutoSpeedLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	content := "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://example.invalid\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nMachineID: 7\nBackend:\n  AutoSpeedLimitConfig:\n    Limit: 20\n    LimitSpeed: 10\n    LimitDuration: 15\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readConfig(path); err == nil {
		t.Fatal("removed automatic speed policy silently accepted")
	}
}

func TestReadConfigRejectsUnusedIVCheckOption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	for _, value := range []string{"true", "false"} {
		content := "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://example.invalid\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nMachineID: 7\nBackend:\n  DisableIVCheck: " + value + "\n"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(path); err == nil {
			t.Fatalf("unused DisableIVCheck=%s accepted", value)
		}
	}
}

func TestReadConfigRejectsRemovedDNSFlagAndInvalidStrategy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	for _, setting := range []string{"EnableDNS: true", "EnableDNS: false", "DNSType: UnknownStrategy"} {
		content := "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://example.invalid\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nMachineID: 7\nBackend:\n  " + setting + "\n"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(path); err == nil {
			t.Fatal("invalid DNS configuration accepted", setting)
		}
	}
}

func TestReadConfigRejectsOverflowingDurations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	for _, backend := range []string{
		"  RequestTimeout: 9223372037",
		"  GlobalDeviceLimitConfig:\n    Enable: true\n    RedisAddr: localhost:6379\n    Timeout: 2\n    Expiry: 9223372037",
	} {
		if err := os.WriteFile(path, []byte("LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://example.invalid\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nMachineID: 1\nBackend:\n"+backend+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(path); err == nil {
			t.Fatal("overflowing setting accepted", backend)
		}
	}
}
