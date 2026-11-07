package cmd

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/service/controller"
)

func TestSetupProfilesUseExistingDefaults(t *testing.T) {
	for _, profile := range []string{"sspanel-tls", "sspanel-ss2022", "sspanel-reality", "full"} {
		t.Run(profile, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.yml")
			public, shortID, err := createConfig(profile, file)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := readConfig(file)
			if err != nil {
				t.Fatal(err)
			}
			node := cfg.NodesConfig[0]
			if node.PanelType != "SSpanel" || node.ControllerConfig.ListenIP != "0.0.0.0" || node.ControllerConfig.UpdatePeriodic != 60 || cfg.ConnectionConfig.ConnIdle != 30 {
				t.Fatal("minimal config lost runtime defaults")
			}
			if info, err := os.Stat(file); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
				t.Fatal("generated credentials are accessible to other users")
			}
			if profile == "sspanel-ss2022" && (node.ApiConfig.NodeType != "Shadowsocks" || node.ControllerConfig.CertConfig != nil) {
				t.Fatal("SS2022 profile requires unnecessary TLS settings")
			}
			if profile == "sspanel-reality" {
				r := node.ControllerConfig.REALITYConfigs
				private, err := base64.RawURLEncoding.DecodeString(r.PrivateKey)
				if err != nil {
					t.Fatal(err)
				}
				key, err := ecdh.X25519().NewPrivateKey(private)
				if err != nil {
					t.Fatal(err)
				}
				if public != base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()) {
					t.Fatal("reported public key does not match saved private key")
				}
				if data, err := hex.DecodeString(shortID); err != nil || len(data) != 8 || r.ShortIds[0] != shortID {
					t.Fatal("invalid REALITY Short ID")
				}
				if _, err := controller.InboundBuilder(node.ControllerConfig, &api.NodeInfo{NodeType: "Vless", Port: 12345, TransportProtocol: "tcp"}, "setup"); err != nil {
					t.Fatalf("generated REALITY settings cannot build: %v", err)
				}
			}
		})
	}
}

func TestInitDoesNotOverwriteExistingConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yml")
	const original = "existing-secret-configuration"
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := createConfig("sspanel-reality", file); err == nil {
		t.Fatal("existing configuration overwritten")
	}
	got, err := os.ReadFile(file)
	if err != nil || string(got) != original {
		t.Fatal("existing file changed")
	}
}

func TestInitReportsOnlyPublicRealityParameters(t *testing.T) {
	file := filepath.Join(t.TempDir(), "node.yaml")
	command := newInitCommand()
	var output bytes.Buffer
	command.SetOut(&output)
	command.SetErr(&output)
	command.SetArgs([]string{"--profile", "sspanel-reality", "--output", file})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	cfg, err := readConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	private := cfg.NodesConfig[0].ControllerConfig.REALITYConfigs.PrivateKey
	if strings.Contains(output.String(), private) || !strings.Contains(output.String(), "REALITY public key:") || !strings.Contains(output.String(), "Short ID:") {
		t.Fatal("CLI printed private credentials or omitted required public parameters")
	}
}

func TestInitRejectsUnknownProfilesAndNonYamlPaths(t *testing.T) {
	for _, tc := range []struct{ profile, filename string }{{"unknown", "node.yml"}, {"sspanel-tls", "node.yml.example"}} {
		path := filepath.Join(t.TempDir(), tc.filename)
		if _, _, err := createConfig(tc.profile, path); err == nil {
			t.Fatal("invalid setup accepted")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("failed setup created an output file")
		}
	}
}

func TestGeneratedRealityKeysDifferBetweenNodes(t *testing.T) {
	dir := t.TempDir()
	a, _, err := createConfig("sspanel-reality", filepath.Join(dir, "one.yml"))
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := createConfig("sspanel-reality", filepath.Join(dir, "two.yml"))
	if err != nil || a == b {
		t.Fatal("node configurations reused REALITY credentials")
	}
}
