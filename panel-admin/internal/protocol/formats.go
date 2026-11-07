package protocol

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type SubscriptionNode struct {
	ID                  uint64
	Name, Kind, Address string
	Settings            Settings
}
type SubscriptionData struct {
	Name, BaseURL           string
	Upload, Download, Quota int64
	ExpiresAt               *time.Time
	Nodes                   []SubscriptionNode
	Credentials             Credentials
}
type SubscriptionFormat struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	CompatibleNodes int               `json:"compatible_nodes"`
	ExcludedNodes   []FormatExclusion `json:"excluded_nodes"`
}
type FormatExclusion struct {
	NodeID uint64 `json:"node_id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}
type SubscriptionOutput struct {
	Body                  []byte
	ContentType, Filename string
	NodeCount, InfoCount  int
	Excluded              []FormatExclusion
}

var subscriptionFormats = []SubscriptionFormat{
	{ID: "base64", Name: "通用订阅（Base64）", Description: "Shadowrocket、v2rayN 等支持分享链接的客户端"},
	{ID: "clash", Name: "Clash 通用", Description: "通用 YAML；VMess / Trojan / SS2022，TCP / WS / gRPC"},
	{ID: "mihomo", Name: "Mihomo / Clash.Meta", Description: "现代 YAML；支持 VLESS / REALITY / HTTPUpgrade / XHTTP / Encryption"},
	{ID: "singbox", Name: "sing-box", Description: "完整 JSON；支持普通 VLESS，排除与当前内核不兼容的 REALITY 等组合"},
	{ID: "v2rayjson", Name: "V2Ray V5 JSON", Description: "V2Fly 原生 JSON V5，不是 Xray JSON；不支持 VLESS / REALITY"},
	{ID: "v2ray", Name: "VMess 分享列表", Description: "与 SSPanel /v2ray 一致，仅包含 VMess 分享链接"},
	{ID: "trojan", Name: "Trojan 分享列表", Description: "仅包含 Trojan 分享链接"},
	{ID: "ss", Name: "Shadowsocks 分享列表", Description: "当前节点为 SS2022，使用现代 SIP002 编码；旧 SS 客户端不支持 SS2022"},
	{ID: "sip002", Name: "Shadowsocks SIP002", Description: "SS2022 百分号编码的分享链接列表"},
	{ID: "sip008", Name: "Shadowsocks SIP008", Description: "Shadowsocks JSON 服务器列表"},
	{ID: "json", Name: "SSPanel 通用 JSON", Description: "订阅元数据、用量与其他格式入口，不含连接配置"},
	{ID: "links", Name: "通用分享链接列表", Description: "原始 VLESS / VMess / Trojan / SS2022 链接"},
	{ID: "xray", Name: "Xray JSON 配置集", Description: "当前面板所有协议组合；完整配置组成的数组"},
}

func CanonicalFormat(format string) string {
	switch format {
	case "sing-box":
		return "singbox"
	default:
		return format
	}
}
func KnownFormat(format string) bool {
	for _, item := range subscriptionFormats {
		if item.ID == CanonicalFormat(format) {
			return true
		}
	}
	return false
}
func DetectSubscriptionFormat(agent string) string {
	agent = strings.ToLower(agent)
	if strings.Contains(agent, "sing-box") || strings.Contains(agent, "singbox") || isSingBoxApp(agent) {
		return "singbox"
	}
	if strings.Contains(agent, "mihomo") || strings.Contains(agent, "clashmeta") || strings.Contains(agent, "clash.meta") || strings.Contains(agent, "clash-verge") {
		return "mihomo"
	}
	if strings.Contains(agent, "clash") || strings.Contains(agent, "stash") {
		return "clash"
	}
	return "base64"
}
func isSingBoxApp(agent string) bool {
	for _, name := range []string{"sfa", "sfi", "sfm"} {
		if agent == name || strings.HasPrefix(agent, name+"/") || strings.HasPrefix(agent, name+" ") {
			return true
		}
	}
	return false
}
func SubscriptionClient(agent string) string {
	a := strings.ToLower(agent)
	switch {
	case strings.Contains(a, "shadowrocket"):
		return "Shadowrocket"
	case DetectSubscriptionFormat(a) == "clash" || DetectSubscriptionFormat(a) == "mihomo":
		return "Clash/Mihomo"
	case DetectSubscriptionFormat(a) == "singbox":
		return "sing-box"
	case strings.Contains(a, "v2rayng"):
		return "v2rayNG"
	case strings.Contains(a, "v2rayn"):
		return "v2rayN"
	default:
		return "其他"
	}
}

func FormatSupport(format string, n SubscriptionNode) error {
	s := n.Settings
	switch CanonicalFormat(format) {
	case "json", "xray":
		return nil
	case "links", "base64":
		return LinkSupport(n.Kind, s)
	case "v2ray":
		if n.Kind != "vmess" {
			return fmt.Errorf("仅包含 VMess 节点")
		}
		return LinkSupport(n.Kind, s)
	case "trojan":
		if n.Kind != "trojan" {
			return fmt.Errorf("仅包含 Trojan 节点")
		}
		return LinkSupport(n.Kind, s)
	case "ss", "sip002", "sip008":
		if n.Kind != "ss2022" {
			return fmt.Errorf("仅包含 Shadowsocks 节点")
		}
		return nil
	case "clash":
		if n.Kind == "vless" || s.Transport == "httpupgrade" || s.Transport == "xhttp" {
			return fmt.Errorf("Clash 通用格式不输出此组合，请选择 Mihomo / Clash.Meta")
		}
		return nil
	case "mihomo":
		if s.Transport == "xhttp" && n.Kind != "vless" {
			return fmt.Errorf("Mihomo XHTTP 仅支持 VLESS")
		}
		return nil
	case "singbox":
		// sing-box 1.14.4 removes X25519MLKEM768 from its REALITY ClientHello;
		// our pinned XTLS/REALITY requires that share before optional X25519.
		// Native parsing accepts the schema but a real handshake cannot authenticate.
		if s.Security == "reality" {
			return fmt.Errorf("当前 sing-box REALITY 握手与本项目内核不兼容，请使用 Mihomo 或 Xray")
		}
		if s.Transport == "xhttp" {
			return fmt.Errorf("sing-box 不支持 XHTTP")
		}
		if s.VLESSEncryption {
			return fmt.Errorf("sing-box 不支持 VLESS Encryption")
		}
		if s.AllowUDP443 {
			return fmt.Errorf("此格式不输出 Vision 的 UDP443 变体，请使用 Xray JSON")
		}
		return nil
	case "v2rayjson":
		if n.Kind == "vless" {
			return fmt.Errorf("V2Fly V5 格式不支持本项目的 VLESS / REALITY 扩展")
		}
		if s.Transport == "xhttp" {
			return fmt.Errorf("V2Fly V5 不支持 XHTTP")
		}
		return nil
	default:
		return fmt.Errorf("未知订阅格式")
	}
}
func SubscriptionCatalog(nodes []SubscriptionNode) []SubscriptionFormat {
	result := make([]SubscriptionFormat, 0, len(subscriptionFormats))
	for _, f := range subscriptionFormats {
		f.ExcludedNodes = make([]FormatExclusion, 0)
		for _, n := range nodes {
			if err := FormatSupport(f.ID, n); err != nil {
				f.ExcludedNodes = append(f.ExcludedNodes, FormatExclusion{n.ID, n.Name, err.Error()})
			} else {
				f.CompatibleNodes++
			}
		}
		result = append(result, f)
	}
	return result
}
func clientPort(s Settings) int {
	if s.PublicPort != 0 {
		return s.PublicPort
	}
	return s.Port
}
func clientPassword(s Settings, c Credentials) string {
	return s.ServerKey + ":" + SS2022UserKey(c.Password, s.Method)
}
func udpEnabled(s Settings) bool { return s.UDP == nil || *s.UDP }

func (d SubscriptionData) Used() uint64 { return uint64(max(0, d.Upload)) + uint64(max(0, d.Download)) }
func (d SubscriptionData) Remaining() uint64 {
	if d.Quota <= 0 || d.Used() >= uint64(d.Quota) {
		return 0
	}
	return uint64(d.Quota) - d.Used()
}
func trafficText(bytes uint64) string {
	const unit = uint64(1024)
	labels := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}
	i := 0
	value := float64(bytes)
	for value >= float64(unit) && i < len(labels)-1 {
		value /= float64(unit)
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.2f %s", value, labels[i])
}
func (d SubscriptionData) InfoNames() []string {
	remaining := "不限量"
	if d.Quota > 0 {
		remaining = trafficText(d.Remaining())
	}
	expiry := "长期有效"
	if d.ExpiresAt != nil {
		expiry = d.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")
	}
	return []string{"剩余流量：" + remaining, "已用流量：" + trafficText(d.Used()), "套餐到期：" + expiry}
}
func uniqueNodeNames(nodes []SubscriptionNode) []SubscriptionNode {
	result := append([]SubscriptionNode(nil), nodes...)
	used := map[string]bool{"DIRECT": true, "REJECT": true, "节点选择": true, "自动选择": true, "select": true, "auto": true, "direct": true}
	for i := range result {
		name := result[i].Name
		if used[name] || strings.HasPrefix(name, "剩余流量：") || strings.HasPrefix(name, "已用流量：") || strings.HasPrefix(name, "套餐到期：") {
			name = fmt.Sprintf("%s [#%d]", name, result[i].ID)
		}
		for used[name] {
			name += "_"
		}
		result[i].Name = name
		used[name] = true
	}
	return result
}
func withInformationNodes(nodes []SubscriptionNode, d SubscriptionData, enabled bool) ([]SubscriptionNode, int) {
	if !enabled || len(nodes) == 0 {
		return nodes, 0
	}
	result := make([]SubscriptionNode, 0, len(nodes)+3)
	for _, name := range d.InfoNames() {
		n := nodes[0]
		n.Name = name
		result = append(result, n)
	}
	return append(result, nodes...), 3
}

func RenderSubscription(format string, d SubscriptionData, info bool) (SubscriptionOutput, error) {
	format = CanonicalFormat(format)
	out := SubscriptionOutput{ContentType: "text/plain; charset=utf-8", Filename: "subscription.txt", Excluded: make([]FormatExclusion, 0)}
	if !KnownFormat(format) {
		return out, fmt.Errorf("未知订阅格式")
	}
	nodes := make([]SubscriptionNode, 0, len(d.Nodes))
	for _, n := range d.Nodes {
		if err := FormatSupport(format, n); err != nil {
			out.Excluded = append(out.Excluded, FormatExclusion{n.ID, n.Name, err.Error()})
		} else {
			nodes = append(nodes, n)
		}
	}
	nodes = uniqueNodeNames(nodes)
	out.NodeCount = len(nodes)
	var value any
	switch format {
	case "json":
		expire := int64(0)
		date := "长期有效"
		if d.ExpiresAt != nil {
			expire = d.ExpiresAt.Unix()
			date = d.ExpiresAt.UTC().Format("2006-01-02 15:04:05")
		}
		urls := map[string]string{}
		for _, f := range subscriptionFormats {
			urls[f.ID] = d.BaseURL + "/" + f.ID
		}
		urls["sing-box"] = d.BaseURL + "/singbox"
		var remaining any = d.Remaining()
		if d.Quota == 0 {
			remaining = nil
		}
		value = map[string]any{"version": 4, "sub_name": "Panel Admin", "email": "", "user_name": d.Name, "class": 0, "class_expire_date": date, "total_traffic": d.Quota, "used_upload_traffic": d.Upload, "used_download_traffic": d.Download, "used_traffic": d.Used(), "remaining_traffic": remaining, "traffic_unlimited": d.Quota == 0, "expire": expire, "sub_url": urls}
	case "xray":
		profiles := make([]map[string]any, 0, len(nodes))
		for _, n := range nodes {
			profiles = append(profiles, ClientProfile(n.Kind, n.Address, n.Name, n.Settings, d.Credentials))
		}
		value = profiles
	case "sip008":
		servers := make([]map[string]any, 0, len(nodes))
		for _, n := range nodes {
			servers = append(servers, map[string]any{"id": fmt.Sprint(n.ID), "remarks": n.Name, "server": n.Address, "server_port": clientPort(n.Settings), "method": n.Settings.Method, "password": clientPassword(n.Settings, d.Credentials)})
		}
		result := map[string]any{"version": 1, "servers": servers, "bytes_used": d.Used()}
		if d.Quota > 0 {
			result["bytes_remaining"] = d.Remaining()
		}
		value = result
	case "clash", "mihomo":
		real := nodes
		nodes, out.InfoCount = withInformationNodes(nodes, d, info)
		value = clashConfig(nodes, real, d.Credentials)
		out.ContentType = "application/yaml; charset=utf-8"
		out.Filename = "subscription.yaml"
		body, err := yaml.Marshal(value)
		out.Body = body
		return out, err
	case "singbox":
		real := nodes
		nodes, out.InfoCount = withInformationNodes(nodes, d, info)
		value = singboxConfig(nodes, real, d.Credentials)
	case "v2rayjson":
		value = v2rayConfig(nodes, d.Credentials)
	default:
		nodes, out.InfoCount = withInformationNodes(nodes, d, info)
		links := make([]string, 0, len(nodes))
		for _, n := range nodes {
			link, err := ShareLink(n.Kind, n.Address, n.Name, n.Settings, d.Credentials)
			if err != nil {
				return out, err
			}
			links = append(links, link)
		}
		text := strings.Join(links, "\n")
		if len(links) > 0 {
			text += "\n"
		}
		if format == "base64" {
			text = base64.StdEncoding.EncodeToString([]byte(text))
		}
		out.Body = []byte(text)
		return out, nil
	}
	out.ContentType = "application/json; charset=utf-8"
	out.Filename = "subscription.json"
	var err error
	out.Body, err = json.Marshal(value, json.Deterministic(true))
	return out, err
}

// SubscriptionUserinfo uses byte counters and zero for unlimited/no expiry.
func SubscriptionUserinfo(d SubscriptionData) string {
	expire := int64(0)
	if d.ExpiresAt != nil {
		expire = d.ExpiresAt.Unix()
	}
	return fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", d.Upload, d.Download, d.Quota, expire)
}
