package protocol

import (
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
)

type RealitySettings struct {
	Target      string   `json:"target"`
	ServerNames []string `json:"server_names"`
	PrivateKey  string   `json:"private_key,omitempty"`
	PublicKey   string   `json:"public_key,omitempty"`
	ShortIDs    []string `json:"short_ids"`
	Fingerprint string   `json:"fingerprint"`
}

func validateVLESS(s *Settings) error {
	if s.Flow == "" {
		s.AllowUDP443 = false
	}
	if s.VLESSEncryption {
		if s.VLESSKey == "" {
			key, err := mlkem.GenerateKey768()
			if err != nil {
				return err
			}
			s.VLESSKey = base64.RawURLEncoding.EncodeToString(key.Bytes())
		}
		seed, err := base64.RawURLEncoding.DecodeString(s.VLESSKey)
		if err != nil || len(seed) != 64 {
			return errors.New("VLESS Encryption 私钥必须是 Base64URL 编码的 64 字节 ML-KEM-768 seed")
		}
		if _, err := mlkem.NewDecapsulationKey768(seed); err != nil {
			return errors.New("VLESS Encryption 私钥无效")
		}
	} else {
		s.VLESSKey = ""
	}
	if s.Flow != "" && s.Flow != "xtls-rprx-vision" {
		return errors.New("Flow 仅支持留空或 xtls-rprx-vision")
	}
	if s.Flow != "" && !s.VLESSEncryption && (s.Transport != "tcp" || s.Security == "none") {
		return errors.New("Vision 需要 TCP/RAW + TLS/REALITY，或启用 VLESS Encryption")
	}
	if s.Security != "reality" {
		s.Reality = nil
		return nil
	}
	if s.Transport != "tcp" && s.Transport != "xhttp" && s.Transport != "grpc" {
		return errors.New("REALITY 仅支持 TCP/RAW、XHTTP 和 gRPC")
	}
	if s.Reality == nil {
		return errors.New("请填写 REALITY 目标地址和 SNI")
	}
	r := s.Reality
	host, port, err := net.SplitHostPort(r.Target)
	n, e := strconv.Atoi(port)
	if err != nil || !ValidAddress(host) || e != nil || n < 1 || n > 65535 {
		return errors.New("REALITY 目标必须是有效的 域名:端口 或 IP:端口，IPv6 使用方括号")
	}
	if len(r.ServerNames) == 0 && s.ServerName != "" {
		r.ServerNames = []string{s.ServerName}
	}
	if len(r.ServerNames) == 0 || len(r.ServerNames) > 16 {
		return errors.New("REALITY 需要 1–16 个允许的 SNI")
	}
	for i, name := range r.ServerNames {
		name = strings.ToLower(strings.TrimSpace(name))
		if !ValidAddress(name) || net.ParseIP(name) != nil {
			return errors.New("REALITY SNI 必须是完整域名，不支持 IP 或通配符")
		}
		r.ServerNames[i] = name
	}
	s.ServerName = strings.ToLower(s.ServerName)
	if s.ServerName == "" {
		s.ServerName = r.ServerNames[0]
	}
	if !slices.Contains(r.ServerNames, s.ServerName) {
		return errors.New("客户端 SNI 必须在 REALITY 允许的 SNI 列表内")
	}
	if r.PrivateKey == "" {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		r.PrivateKey = base64.RawURLEncoding.EncodeToString(key.Bytes())
	}
	raw, err := base64.RawURLEncoding.DecodeString(r.PrivateKey)
	if err != nil || len(raw) != 32 {
		return errors.New("REALITY 私钥必须是 Base64URL 编码的 32 字节 X25519 密钥")
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return errors.New("REALITY 私钥无效")
	}
	r.PublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	if len(r.ShortIDs) == 0 {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		r.ShortIDs = []string{hex.EncodeToString(raw)}
	}
	if len(r.ShortIDs) > 16 {
		return errors.New("REALITY 最多 16 个 Short ID")
	}
	for i, id := range r.ShortIDs {
		raw, err := hex.DecodeString(id)
		if err != nil || len(raw) < 1 || len(raw) > 8 {
			return errors.New("Short ID 必须为 2–16 位偶数长度十六进制字符串")
		}
		r.ShortIDs[i] = strings.ToLower(id)
	}
	if r.Fingerprint == "" {
		r.Fingerprint = "chrome"
	}
	if !slices.Contains([]string{"chrome", "firefox", "safari", "edge", "ios"}, r.Fingerprint) {
		return errors.New("指纹支持 chrome、firefox、safari、edge、ios")
	}
	return nil
}

// Encryption keys are node-wide; client exports contain only the derived public
// encapsulation key. 1-RTT avoids replay semantics of session-ticket resumption.
func VLESSDecryption(s Settings) string {
	if !s.VLESSEncryption {
		return "none"
	}
	return "mlkem768x25519plus.native.0s." + s.VLESSKey
}
func VLESSClientEncryption(s Settings) string {
	if !s.VLESSEncryption {
		return "none"
	}
	seed, err := base64.RawURLEncoding.DecodeString(s.VLESSKey)
	if err != nil {
		return ""
	}
	key, err := mlkem.NewDecapsulationKey768(seed)
	if err != nil {
		return ""
	}
	return "mlkem768x25519plus.native.1rtt." + base64.RawURLEncoding.EncodeToString(key.EncapsulationKey().Bytes())
}
