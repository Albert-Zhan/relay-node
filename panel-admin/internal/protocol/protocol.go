// Package protocol is the compatibility boundary. New protocols and a future
// versioned node API can be added without changing persistence or admin auth.
package protocol

import (
	"crypto/rand"
	"crypto/sha3"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"strings"
)

type Settings struct {
	Port            int              `json:"port"`
	PublicPort      int              `json:"public_port"`
	Transport       string           `json:"transport"`
	Security        string           `json:"security"`
	ServerName      string           `json:"server_name"`
	Path            string           `json:"path"`
	ServiceName     string           `json:"service_name"`
	Method          string           `json:"method"`
	ServerKey       string           `json:"server_key,omitempty"`
	UDP             *bool            `json:"udp"`
	AllowUDP443     bool             `json:"allow_udp443"`
	Flow            string           `json:"flow"`
	XHTTPMode       string           `json:"xhttp_mode"`
	Reality         *RealitySettings `json:"reality,omitempty"`
	VLESSEncryption bool             `json:"vless_encryption"`
	VLESSKey        string           `json:"vless_private_key,omitempty"`
}

type Credentials struct {
	UUID     string `json:"uuid"`
	Password string `json:"password"`
}

func Validate(kind string, s *Settings) error {
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("监听端口必须在 1–65535 之间")
	}
	if s.PublicPort < 0 || s.PublicPort > 65535 {
		return errors.New("对外端口必须在 1–65535 之间，0 表示与监听端口相同")
	}
	if s.UDP == nil {
		s.UDP = new(true)
	}
	if s.Transport == "" {
		s.Transport = "tcp"
	}
	if s.Security == "" {
		s.Security = "none"
	}
	switch s.Transport {
	case "raw":
		s.Transport = "tcp"
	case "splithttp":
		s.Transport = "xhttp"
	case "tcp", "ws", "grpc", "httpupgrade", "xhttp":
	default:
		return errors.New("当前支持 TCP/RAW、WebSocket、gRPC、HTTPUpgrade、XHTTP；旧 h2/http 已移除")
	}
	if len(s.ServerName) > 253 || len(s.Path) > 1024 || len(s.ServiceName) > 255 || strings.ContainsAny(s.ServerName, "\r\n") {
		return errors.New("传输参数过长或包含无效字符")
	}
	if s.ServerName != "" && !ValidAddress(s.ServerName) {
		return errors.New("SNI / Host 必须是有效域名或 IP")
	}
	if s.Security != "none" && s.Security != "tls" && s.Security != "reality" {
		return errors.New("传输安全仅支持 none、TLS、REALITY")
	}
	if kind != "vless" && (s.Security == "reality" || s.Flow != "" || s.VLESSEncryption) {
		return errors.New("REALITY、Vision 和 VLESS Encryption 仅用于 VLESS")
	}
	if s.Transport == "xhttp" {
		switch s.XHTTPMode {
		case "":
			s.XHTTPMode = "auto"
		case "auto", "packet-up", "stream-up", "stream-one":
		default:
			return errors.New("XHTTP 模式必须为 auto、packet-up、stream-up 或 stream-one")
		}
	} else {
		s.XHTTPMode = ""
	}
	switch kind {
	case "vless":
		if err := validateVLESS(s); err != nil {
			return err
		}
	case "vmess":
	case "trojan":
		s.Security = "tls"
	case "ss2022":
		if s.Transport != "tcp" || s.Security != "none" {
			return errors.New("SS2022 使用原生 TCP/UDP，不叠加传输或 TLS")
		}
		length := 16
		if s.Method == "" {
			s.Method = "2022-blake3-aes-128-gcm"
		}
		switch s.Method {
		case "2022-blake3-aes-128-gcm":
		case "2022-blake3-aes-256-gcm":
			length = 32
		default:
			return errors.New("SS2022 多用户仅支持 AES-128 / AES-256")
		}
		if s.ServerKey == "" {
			key := make([]byte, length)
			if _, err := rand.Read(key); err != nil {
				return err
			}
			s.ServerKey = base64.StdEncoding.EncodeToString(key)
		}
		key, err := base64.StdEncoding.DecodeString(s.ServerKey)
		if err != nil || len(key) != length {
			return errors.New("SS2022 服务器密钥长度与加密方法不匹配")
		}
	default:
		return errors.New("支持 VLESS、VMess、Trojan、SS2022；其他协议尚未开放")
	}
	if kind != "vless" {
		s.Reality = nil
		s.VLESSKey = ""
		s.VLESSEncryption = false
		s.AllowUDP443 = false
		s.Flow = ""
	}
	if kind != "ss2022" {
		s.Method = ""
		s.ServerKey = ""
	}
	return nil
}

func ValidAddress(address string) bool {
	if net.ParseIP(address) != nil {
		return true
	}
	if len(address) == 0 || len(address) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(address, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func Runtime(kind string, s Settings) (int, map[string]any) {
	sort := 11
	if kind == "trojan" {
		sort = 14
	}
	if kind == "ss2022" {
		sort = 1
	}
	public := s.PublicPort
	if public == 0 {
		public = s.Port
	}
	udp := true
	if s.UDP != nil {
		udp = *s.UDP
	}
	custom := map[string]any{"offset_port_node": s.Port, "offset_port_user": public, "network": s.Transport, "security": s.Security, "host": s.ServerName, "udp": udp}
	if s.Transport == "ws" {
		custom["ws-opts"] = map[string]any{"path": s.Path, "headers": map[string]string{"Host": s.ServerName}}
	}
	if s.Transport == "grpc" {
		custom["grpc-opts"] = map[string]any{"grpc-service-name": s.ServiceName}
	}
	if s.Transport == "httpupgrade" || s.Transport == "xhttp" {
		custom["path"] = s.Path
	}
	if s.Transport == "xhttp" {
		custom["xhttp-opts"] = map[string]any{"mode": s.XHTTPMode}
	}
	if kind == "vless" {
		custom["enable_vless"] = true
		custom["flow"] = s.Flow
		custom["vless_decryption"] = VLESSDecryption(s)
		if s.Security == "reality" && s.Reality != nil {
			r := s.Reality
			custom["enable_reality"] = true
			custom["reality-opts"] = map[string]any{"dest": r.Target, "server_names": r.ServerNames, "private_key": r.PrivateKey, "short_ids": r.ShortIDs}
		}
	}
	if kind == "ss2022" {
		custom["method"] = s.Method
		custom["server_key"] = s.ServerKey
	}
	return sort, custom
}

// SSPanel master derives PSKs from ASCII hex SHA3-256, not raw digest bytes.
func SS2022UserKey(password, method string) string {
	sum := sha3.Sum256([]byte(password))
	h := hex.EncodeToString(sum[:])
	length := 16
	if method == "2022-blake3-aes-256-gcm" {
		length = 32
	}
	return base64.StdEncoding.EncodeToString([]byte(h[:length]))
}
