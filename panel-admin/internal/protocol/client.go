package protocol

// ClientConfig exports a standard Xray outbound; it contains user credentials
// and is returned only to the authenticated administrator, never publicly.
func ClientConfig(kind, address string, s Settings, c Credentials) map[string]any {
	port := s.PublicPort
	if port == 0 {
		port = s.Port
	}
	stream := map[string]any{"network": s.Transport, "security": s.Security}
	if s.Security == "tls" {
		stream["tlsSettings"] = map[string]any{"serverName": s.ServerName}
		if kind == "vless" {
			stream["tlsSettings"].(map[string]any)["fingerprint"] = "chrome"
		}
	}
	if s.Security == "reality" && s.Reality != nil {
		r := s.Reality
		stream["realitySettings"] = map[string]any{"serverName": s.ServerName, "fingerprint": r.Fingerprint, "publicKey": r.PublicKey, "shortId": r.ShortIDs[0]}
	}
	if s.Transport == "xhttp" {
		stream["xhttpSettings"] = map[string]any{"path": s.Path, "host": s.ServerName, "mode": s.XHTTPMode}
	}
	if s.Transport == "ws" {
		stream["wsSettings"] = map[string]any{"path": s.Path, "host": s.ServerName}
	}
	if s.Transport == "grpc" {
		stream["grpcSettings"] = map[string]any{"serviceName": s.ServiceName}
	}
	if s.Transport == "httpupgrade" {
		stream["httpupgradeSettings"] = map[string]any{"path": s.Path, "host": s.ServerName}
	}
	settings := map[string]any{"vnext": []any{map[string]any{"address": address, "port": port, "users": []any{map[string]any{"id": c.UUID, "security": "auto", "alterId": 0}}}}}
	if kind == "vless" {
		clientFlow := s.Flow
		if s.AllowUDP443 && clientFlow == "xtls-rprx-vision" {
			clientFlow += "-udp443"
		}
		settings = map[string]any{"vnext": []any{map[string]any{"address": address, "port": port, "users": []any{map[string]any{"id": c.UUID, "encryption": VLESSClientEncryption(s), "flow": clientFlow}}}}}
		settings["packetEncoding"] = "xudp"
	}
	if kind == "trojan" {
		settings = map[string]any{"servers": []any{map[string]any{"address": address, "port": port, "password": c.UUID}}}
	}
	if kind == "ss2022" {
		settings = map[string]any{"servers": []any{map[string]any{"address": address, "port": port, "method": s.Method, "password": s.ServerKey + ":" + SS2022UserKey(c.Password, s.Method)}}}
	}
	name := kind
	if kind == "ss2022" {
		name = "shadowsocks"
	}
	return map[string]any{"outbounds": []any{map[string]any{"protocol": name, "tag": "proxy", "settings": settings, "streamSettings": stream}}}
}
