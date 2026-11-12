package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestThreeFieldConfigurationAndMultipleNodes(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "node.yml")
	for _, data := range []string{
		"ApiHost: https://panel.example.com/\nApiKey: secret\nNodeID: 7\n",
		"Nodes:\n  - ApiHost: https://panel.example.com\n    ApiKey: secret\n    NodeID: 7\n  - ApiHost: https://panel.example.com\n    ApiKey: secret\n    NodeID: 8\n",
	} {
		if err := os.WriteFile(file, []byte(testLicenseConfig+data), 0600); err != nil {
			t.Fatal(err)
		}
		cfg, err := readConfig(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range cfg.NodesConfig {
			if node.ApiConfig.APIHost != "https://panel.example.com" || node.ApiConfig.Key != "secret" || node.ControllerConfig.CertConfig.CertFile == "" {
				t.Fatal("connection or defaults lost")
			}
		}
		if len(cfg.NodesConfig) == 2 && cfg.NodesConfig[0].ControllerConfig.CertConfig.CertFile == cfg.NodesConfig[1].ControllerConfig.CertConfig.CertFile {
			t.Fatal("nodes unexpectedly share the default certificate")
		}
	}
}

func TestConfigurationRejectsConflictsAndObsoleteOverrides(t *testing.T) {
	const base = "ApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 7\n"
	for _, data := range []string{
		"ApiHost: https://panel.example.com\nNodeID: 7\n",
		"ApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 0\n",
		base + "NodeType: Vless\n",
		"ApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 1.5\n",
		"ApiHost: https://panel.example.com\nApiKey: secret\nNodeID: true\n",
		base + "ConnectionConfig:\n  Handshake: -1\n",
		base + "ConnectionConfig:\n  Handshake: 4294967296\n",
		base + "PanelType: NewV2board\n",
		base + "ApiConfig: {}\n",
		base + "Backend:\n  EnableREALITY: true\n",
		base + "Nodes:\n  - ApiHost: https://other.example.com\n    ApiKey: secret\n    NodeID: 1\n",
		"Nodes:\n  - ApiHost: https://panel.example.com/\n    ApiKey: a\n    NodeID: 7\n  - ApiHost: https://panel.example.com\n    ApiKey: b\n    NodeID: 7\n",
		"Nodes:\n  - PanelType: SSpanel\n    ApiConfig:\n      ApiHost: https://panel.example.com\n      ApiKey: secret\n      NodeID: 7\n",
	} {
		file := filepath.Join(t.TempDir(), "node.yml")
		if err := os.WriteFile(file, []byte(testLicenseConfig+data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(file); err == nil {
			t.Fatalf("invalid configuration accepted: %s", data)
		}
	}
	for _, host := range []string{"ftp://panel.example.com", "https://panel.example.com/admin", "https://user:secret@panel.example.com", "https://panel.example.com/?key=secret", "https://panel.example.com/#fragment", "://broken"} {
		file := filepath.Join(t.TempDir(), "node.yml")
		if err := os.WriteFile(file, []byte(testLicenseConfig+"ApiHost: "+host+"\nApiKey: secret\nNodeID: 1\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(file); err == nil {
			t.Fatal("non-root or invalid panel URL accepted")
		}
	}
}

func TestBackendPathsResolveBesideConfiguration(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "node.yml")
	data := "ApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 1\nDnsConfigPath: dns.json\nBackend:\n  RuleListPath: rules.txt\n  CertConfig:\n    CertMode: file\n    CertFile: cert.pem\n    KeyFile: key.pem\n"
	if err := os.WriteFile(file, []byte(testLicenseConfig+data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := readConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	node := cfg.NodesConfig[0]
	if cfg.DnsConfigPath != filepath.Join(dir, "dns.json") || node.ApiConfig.RuleListPath != filepath.Join(dir, "rules.txt") || node.ControllerConfig.CertConfig.KeyFile != filepath.Join(dir, "key.pem") {
		t.Fatal("paths depend on the current working directory")
	}
}
