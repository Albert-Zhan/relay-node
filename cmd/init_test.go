package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInitTemplatesUseAutomaticProtocolAndDefaults(t *testing.T) {
	for _, full := range []bool{false, true} {
		file := filepath.Join(t.TempDir(), "config.yml")
		if err := createConfig(full, file); err != nil {
			t.Fatal(err)
		}
		if _, e := readConfig(file); e == nil {
			t.Fatal("accepted missing license")
		}
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(file, bytes.Replace(raw, []byte(`LicenseCode: ""`), []byte("LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"), 1), 0600); e != nil {
			t.Fatal(e)
		}
		cfg, err := readConfig(file)
		if err != nil {
			t.Fatal(err)
		}
		node := cfg.Machine
		if node.ApiConfig.MachineID != 1 || node.ControllerConfig.ListenIP != "0.0.0.0" || node.ControllerConfig.UpdatePeriodic != 60 || cfg.ConnectionConfig.ConnIdle != 30 {
			t.Fatal("configuration lost defaults")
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
	if len(strings.Split(strings.TrimSpace(string(data)), "\n")) != 4 || strings.Contains(string(data), "NodeType") {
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
