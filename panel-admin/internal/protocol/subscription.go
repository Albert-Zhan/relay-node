package protocol

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// LinkSupport reports lossy combinations before generating a subscription.
func LinkSupport(kind string, s Settings) error {
	switch kind {
	case "vless", "trojan", "ss2022":
		return nil
	case "vmess":
		if s.Transport == "xhttp" {
			return errors.New("VMess XHTTP 的分享链接不能可靠表达 mode，请使用 Xray JSON")
		}
		return nil
	default:
		return errors.New("该协议尚不支持分享链接")
	}
}

// ShareLink preserves credentials and transport parameters; JSON export remains
// available when a link format cannot represent a combination without loss.
func ShareLink(kind, address, name string, s Settings, c Credentials) (string, error) {
	if err := LinkSupport(kind, s); err != nil {
		return "", err
	}
	port := s.PublicPort
	if port == 0 {
		port = s.Port
	}
	if kind == "vmess" {
		path := s.Path
		if s.Transport == "grpc" {
			path = s.ServiceName
		}
		tls := ""
		if s.Security == "tls" {
			tls = "tls"
		}
		data, err := json.Marshal(map[string]string{"v": "2", "ps": name, "add": address, "port": strconv.Itoa(port), "id": c.UUID, "aid": "0", "scy": "auto", "net": s.Transport, "type": "none", "host": s.ServerName, "path": path, "tls": tls, "sni": s.ServerName})
		if err != nil {
			return "", err
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(data), nil
	}
	u := &url.URL{Scheme: kind, Host: net.JoinHostPort(address, strconv.Itoa(port)), Fragment: name}
	if kind == "ss2022" {
		u.Scheme = "ss"
		// SIP002 forbids Base64-encoding AEAD-2022 userinfo. Both the method
		// and the composite server:user key must be percent encoded instead.
		password := s.ServerKey + ":" + SS2022UserKey(c.Password, s.Method)
		return "ss://" + url.QueryEscape(s.Method) + ":" + url.QueryEscape(password) + "@" + strings.TrimPrefix(u.String(), "ss://"), nil
	}
	u.User = url.User(c.UUID) // Trojan's credential is the same UUID used by its inbound.
	q := url.Values{"type": {s.Transport}, "security": {s.Security}}
	if s.ServerName != "" {
		q.Set("sni", s.ServerName)
	}
	switch s.Transport {
	case "ws", "httpupgrade":
		q.Set("path", s.Path)
		if s.ServerName != "" {
			q.Set("host", s.ServerName)
		}
	case "grpc":
		q.Set("serviceName", s.ServiceName)
	case "xhttp":
		q.Set("path", s.Path)
		q.Set("mode", s.XHTTPMode)
		if s.ServerName != "" {
			q.Set("host", s.ServerName)
		}
	}
	if kind == "vless" {
		q.Set("encryption", VLESSClientEncryption(s))
		q.Set("packetEncoding", "xudp")
		flow := clientFlow(s)
		if flow != "" {
			q.Set("flow", flow)
		}
		if s.Security == "tls" {
			q.Set("fp", "chrome")
		}
	}
	if s.Security == "reality" && s.Reality != nil {
		q.Set("pbk", s.Reality.PublicKey)
		q.Set("fp", s.Reality.Fingerprint)
		if len(s.Reality.ShortIDs) > 0 {
			q.Set("sid", s.Reality.ShortIDs[0])
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func clientFlow(s Settings) string {
	if s.AllowUDP443 && s.Flow == "xtls-rprx-vision" {
		return s.Flow + "-udp443"
	}
	return s.Flow
}

// ClientProfile is one complete Xray configuration. A JSON subscription is an
// array of these profiles, imported by a compatible client manager one at a time.
func ClientProfile(kind, address, name string, s Settings, c Credentials) map[string]any {
	config := ClientConfig(kind, address, s, c)
	config["remarks"] = name
	config["log"] = map[string]any{"loglevel": "warning"}
	config["inbounds"] = []any{map[string]any{"tag": "socks", "listen": "127.0.0.1", "port": 10808, "protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": true}}}
	return config
}
