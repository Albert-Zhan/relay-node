package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfigurationRejectsConflictsAndObsoleteOverrides(t *testing.T) {
	const base = "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nMachineID: 7\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"
	for _, data := range []string{
		"LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 7\n",
		"Nodes:\n  - ApiHost: https://panel.example.com\n    ApiKey: secret\n    NodeID: 1\n",
		"LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nMachineID: 1\nMachineToken: invalid\n",
		base + "Nodes: []\n",
		"LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nNodeID: 7\n",
		"LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 0\n",
		base + "NodeType: Vless\n",
		"LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nApiKey: secret\nNodeID: 1.5\n",
		"LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nApiKey: secret\nNodeID: true\n",
		base + "ConnectionConfig:\n  Handshake: -1\n",
		base + "ConnectionConfig:\n  Handshake: 4294967296\n",
		base + "Backend:\n  CertConfig:\n    CertMode: file\n    CertFile: cert.pem\n    KeyFile: key.pem\n",
		base + "Backend:\n  CertConfig:\n    CertMode: dns\n",
		base + "PanelType: NewV2board\n",
		base + "ApiConfig: {}\n",
		base + "Backend:\n  EnableREALITY: true\n",
		base + "Nodes:\n  - ApiHost: https://other.example.com\n    ApiKey: secret\n    NodeID: 1\n",
		"Nodes:\n  - ApiHost: https://panel.example.com/\n    ApiKey: a\n    NodeID: 7\n  - ApiHost: https://panel.example.com\n    ApiKey: b\n    NodeID: 7\n",
		"Nodes:\n  - PanelType: SSpanel\n    ApiConfig:\n      ApiHost: https://panel.example.com\n      ApiKey: secret\n      NodeID: 7\n",
	} {
		file := filepath.Join(t.TempDir(), "node.yml")
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(file); err == nil {
			t.Fatalf("invalid configuration accepted: %s", data)
		}
	}
	for _, host := range []string{"http://panel.example.com", "ftp://panel.example.com", "https://panel.example.com/admin", "https://user:secret@panel.example.com", "https://panel.example.com/?key=secret", "https://panel.example.com/#fragment", "://broken"} {
		file := filepath.Join(t.TempDir(), "node.yml")
		if err := os.WriteFile(file, []byte("LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: "+host+"\nMachineID: 1\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n"), 0600); err != nil {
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
	data := "LicenseCode: rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\nApiHost: https://panel.example.com\nMachineID: 1\nMachineToken: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\nDnsConfigPath: dns.json\nBackend:\n  RuleListPath: rules.txt\n"
	if err := os.WriteFile(file, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := readConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	node := cfg.Machine
	if cfg.DnsConfigPath != filepath.Join(dir, "dns.json") || node.ApiConfig.RuleListPath != filepath.Join(dir, "rules.txt") {
		t.Fatal("paths depend on the current working directory")
	}
}
