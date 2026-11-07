package protocol

import (
	"encoding/base64"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func subscriptionFixtureNodes(t *testing.T) []SubscriptionNode {
	t.Helper()
	nodes := make([]SubscriptionNode, 0)
	add := func(kind string, s Settings) {
		t.Helper()
		if err := Validate(kind, &s); err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, SubscriptionNode{ID: uint64(len(nodes) + 1), Name: kind + " " + s.Transport + " " + s.Security, Kind: kind, Address: "127.0.0.1", Settings: s})
	}
	for _, kind := range []string{"vmess", "trojan", "vless"} {
		for _, transport := range []string{"tcp", "ws", "grpc", "httpupgrade", "xhttp"} {
			add(kind, Settings{Port: 24443, Transport: transport, Security: "tls", ServerName: "localhost", Path: "/test", ServiceName: "test", XHTTPMode: "stream-up"})
		}
	}
	for _, transport := range []string{"tcp", "grpc", "xhttp"} {
		add("vless", Settings{Port: 24443, Transport: transport, Security: "reality", ServerName: "localhost", Path: "/test", ServiceName: "test", Reality: &RealitySettings{Target: "localhost:443"}})
	}
	for _, transport := range []string{"tcp", "ws", "grpc", "httpupgrade", "xhttp"} {
		add("vless", Settings{Port: 24443, Transport: transport, Security: "none", ServerName: "localhost", Path: "/test", ServiceName: "test", VLESSEncryption: true, Flow: "xtls-rprx-vision"})
	}
	for _, method := range []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm"} {
		add("ss2022", Settings{Port: 24443, Method: method})
	}
	return nodes
}
func formatTestData(nodes []SubscriptionNode) SubscriptionData {
	return SubscriptionData{Name: "Subscriber", BaseURL: "https://panel.example.com/sub/token", Upload: (283*(1<<30) + 50) / 100, Download: 40 * (1 << 30), Quota: 130 * (1 << 30), Nodes: nodes, Credentials: Credentials{UUID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee", Password: "format-test-secret"}}
}
func TestSubscriptionFormatsAndInformation(t *testing.T) {
	nodes := subscriptionFixtureNodes(t)
	data := formatTestData(nodes)
	if got := data.InfoNames(); !slices.Equal(got, []string{"剩余流量：87.17 GiB", "已用流量：42.83 GiB", "套餐到期：长期有效"}) {
		t.Fatal(got)
	}
	for _, format := range subscriptionFormats {
		t.Run(format.ID, func(t *testing.T) {
			out, err := RenderSubscription(format.ID, data, true)
			if err != nil {
				t.Fatal(err)
			}
			if out.NodeCount+len(out.Excluded) != len(nodes) {
				t.Fatal("membership not accounted for")
			}
			if format.ID == "json" || format.ID == "xray" || format.ID == "singbox" || format.ID == "sip008" || format.ID == "v2rayjson" {
				var v any
				if err := json.Unmarshal(out.Body, &v); err != nil {
					t.Fatal(err)
				}
			}
			if format.ID == "clash" || format.ID == "mihomo" {
				var v any
				if err := yaml.Unmarshal(out.Body, &v); err != nil {
					t.Fatal(err)
				}
			}
			for _, n := range nodes {
				for _, private := range []string{n.Settings.VLESSKey, func() string {
					if n.Settings.Reality != nil {
						return n.Settings.Reality.PrivateKey
					}
					return ""
				}()} {
					if private != "" && strings.Contains(string(out.Body), private) {
						t.Fatal("private key leaked")
					}
				}
			}
		})
	}
	data.Nodes = []SubscriptionNode{nodes[0]}
	with, err := RenderSubscription("base64", data, true)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(string(with.Body))
	if err != nil {
		t.Fatal(err)
	}
	if with.InfoCount != 3 || len(strings.Split(strings.TrimSpace(string(raw)), "\n")) != 4 {
		t.Fatal("information nodes missing")
	}
	first := strings.Split(strings.TrimSpace(string(raw)), "\n")[0]
	encoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(first, "vmess://"))
	if err != nil {
		t.Fatal(err)
	}
	var info map[string]string
	if err = json.Unmarshal(encoded, &info); err != nil {
		t.Fatal(err)
	}
	if info["ps"] != "剩余流量：87.17 GiB" || info["id"] != data.Credentials.UUID {
		t.Fatal("information entry is not a working alias")
	}
	without, _ := RenderSubscription("links", data, false)
	if without.InfoCount != 0 || len(strings.Split(strings.TrimSpace(string(without.Body)), "\n")) != 1 {
		t.Fatal("information opt-out failed")
	}
	data.Quota = 0
	if data.InfoNames()[0] != "剩余流量：不限量" {
		t.Fatal("unlimited traffic")
	}
	expire := time.Date(2027, 1, 2, 3, 4, 0, 0, time.UTC)
	data.ExpiresAt = &expire
	if !strings.Contains(data.InfoNames()[2], "2027-01-02 03:04 UTC") || !strings.Contains(SubscriptionUserinfo(data), "expire=1798859040") {
		t.Fatal("expiry encoding")
	}
	data.Quota = 10
	if data.Remaining() != 0 {
		t.Fatal("negative remaining traffic")
	}
}
func TestFormatDetectionAndStableNames(t *testing.T) {
	for ua, want := range map[string]string{"Shadowrocket/1.0": "base64", "ClashMetaForAndroid": "mihomo", "mihomo/1.19": "mihomo", "sing-box/1.14": "singbox", "SFA/1.14": "singbox", "SFA 1.14": "singbox", "SFI": "singbox", "v2rayN/7": "base64"} {
		if got := DetectSubscriptionFormat(ua); got != want {
			t.Fatalf("%s: %s", ua, got)
		}
	}
	if SubscriptionClient("v2rayNG/1") != "v2rayNG" || SubscriptionClient("v2rayN/7") != "v2rayN" {
		t.Fatal("client families overlap")
	}
	for _, name := range []string{"json", "clash", "singbox", "v2rayjson", "sip008", "sip002", "ss", "v2ray", "trojan", "mihomo", "sing-box"} {
		if !KnownFormat(name) {
			t.Fatal("missing PHP format", name)
		}
	}
	data := formatTestData(subscriptionFixtureNodes(t)[:3])
	data.Nodes[0].Name = "DIRECT"
	data.Nodes[1].Name = "duplicate"
	data.Nodes[2].Name = "duplicate"
	out, err := RenderSubscription("clash", data, true)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Proxies []struct {
			Name string `yaml:"name"`
		} `yaml:"proxies"`
		Groups []struct {
			Names []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
	}
	if err = yaml.Unmarshal(out.Body, &cfg); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range cfg.Proxies {
		if seen[p.Name] || p.Name == "DIRECT" {
			t.Fatal("duplicate or reserved name")
		}
		seen[p.Name] = true
	}
	for _, g := range cfg.Groups {
		for _, name := range g.Names {
			if strings.HasPrefix(name, "剩余流量：") || strings.HasPrefix(name, "已用流量：") || strings.HasPrefix(name, "套餐到期：") {
				t.Fatal("information node entered automatic group")
			}
		}
	}
}

// Optional validation with pinned, independently downloaded client binaries.
// These checks parse real configurations; no test starts a public listener.
func TestNativeSubscriptionClients(t *testing.T) {
	nodes := subscriptionFixtureNodes(t)
	for _, test := range []struct{ format, env string }{
		{"clash", "PANEL_TEST_MIHOMO"}, {"mihomo", "PANEL_TEST_MIHOMO"}, {"singbox", "PANEL_TEST_SINGBOX"}, {"v2rayjson", "PANEL_TEST_V2RAY"},
	} {
		t.Run(test.format, func(t *testing.T) {
			binary := os.Getenv(test.env)
			if binary == "" {
				t.Skip("set " + test.env + " for native client validation")
			}
			fixtures := [][]SubscriptionNode{nil, nodes}
			for _, n := range nodes {
				fixtures = append(fixtures, []SubscriptionNode{n})
			}
			for i, fixture := range fixtures {
				d := formatTestData(fixture)
				out, err := RenderSubscription(test.format, d, true)
				if err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				file := filepath.Join(dir, "config.json")
				if err = os.WriteFile(file, out.Body, 0600); err != nil {
					t.Fatal(err)
				}
				args := []string{}
				switch test.format {
				case "clash", "mihomo":
					args = []string{"-t", "-f", file, "-d", dir}
				case "singbox":
					args = []string{"check", "-c", file}
				case "v2rayjson":
					args = []string{"test", "-format", "jsonv5", "-c", file}
				}
				output, err := exec.Command(binary, args...).CombinedOutput()
				if err != nil {
					t.Fatalf("fixture %d rejected (%d real nodes): %v\n%s", i, out.NodeCount, err, output)
				}
			}
		})
	}
}

func TestSingboxRejectsRealityHandshakeButKeepsOrdinaryVLESS(t *testing.T) {
	nodes := subscriptionFixtureNodes(t)
	for _, n := range nodes {
		if n.Settings.Security == "reality" {
			for _, fp := range []string{"chrome", "firefox", "safari", "edge", "ios"} {
				n.Settings.Reality.Fingerprint = fp
				err := FormatSupport("singbox", n)
				if err == nil || !strings.Contains(err.Error(), "REALITY 握手") {
					t.Fatal("incompatible handshake advertised", fp, err)
				}
			}
			data := formatTestData([]SubscriptionNode{n})
			out, err := RenderSubscription("singbox", data, true)
			if err != nil || out.NodeCount != 0 || out.InfoCount != 0 || len(out.Excluded) != 1 {
				t.Fatal("incompatible REALITY alias escaped filter", out, err)
			}
		} else if n.Kind == "vless" && !n.Settings.VLESSEncryption && n.Settings.Transport != "xhttp" {
			if err := FormatSupport("singbox", n); err != nil {
				t.Fatal("ordinary VLESS unnecessarily excluded", n.Settings.Transport, err)
			}
		}
	}
}

func TestSingboxTLSVMessDoesNotNegotiateZeroSecurity(t *testing.T) {
	nodes := subscriptionFixtureNodes(t)
	for _, n := range nodes {
		if n.Kind != "vmess" || n.Settings.Transport == "xhttp" {
			continue
		}
		out, err := RenderSubscription("singbox", formatTestData([]SubscriptionNode{n}), false)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Outbounds []struct {
				Type     string `json:"type"`
				Security string `json:"security"`
			} `json:"outbounds"`
		}
		if err := json.Unmarshal(out.Body, &cfg); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, p := range cfg.Outbounds {
			if p.Type == "vmess" {
				found = true
				if p.Security != "aes-128-gcm" {
					t.Fatal("auto+TLS is rewritten to unsupported zero", n.Settings.Transport, p.Security)
				}
			}
		}
		if !found {
			t.Fatal("TLS VMess dropped instead of fixed", n.Settings.Transport)
		}
	}
}
