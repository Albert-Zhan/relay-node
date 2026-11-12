package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testLicenseConfig = "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n"

func TestInitTemplatesUseAutomaticProtocolAndDefaults(t *testing.T) {
	for _, full := range []bool{false, true} {
		file := filepath.Join(t.TempDir(), "config.yml")
		if err := createConfig(full, file); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(file); err == nil || !strings.Contains(err.Error(), "LicenseCode is required") {
			t.Fatalf("unfilled license should be rejected: %v", err)
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		data = bytes.Replace(data, []byte("LicenseCode: \"\"\n"), []byte(testLicenseConfig), 1)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := readConfig(file)
		if err != nil {
			t.Fatal(err)
		}
		node := cfg.NodesConfig[0]
		if node.ApiConfig.NodeID != 1 || node.ControllerConfig.ListenIP != "0.0.0.0" || node.ControllerConfig.UpdatePeriodic != 60 || cfg.ConnectionConfig.ConnIdle != 30 {
			t.Fatal("configuration lost defaults")
		}
		if node.ControllerConfig.CertConfig.CertFile != filepath.Join(filepath.Dir(file), "certs", "1", "fullchain.pem") {
			t.Fatal("unexpected certificate convention")
		}
		if info, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
			t.Fatal("unsafe file permissions")
		}
	}
}

func TestInitDoesNotOverwriteExistingConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yml")
	const original = "existing-secret-configuration"
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := createConfig(false, file); err == nil {
		t.Fatal("existing configuration overwritten")
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != original {
		t.Fatal("existing file changed")
	}
}

func TestInitCommandWritesMinimalConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "node.yaml")
	command := newInitCommand()
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	command.SetArgs([]string{"--output", file})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(strings.Split(strings.TrimSpace(string(data)), "\n")) != 4 || !strings.Contains(string(data), "LicenseCode:") || strings.Contains(string(data), "NodeType") {
		t.Fatal("minimal configuration is no longer minimal")
	}
}

func TestInitRejectsNonYamlPaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.yml.example")
	if err := createConfig(false, path); err == nil {
		t.Fatal("invalid setup accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("failed setup created an output file")
	}
}
