package protocol

func clashProxy(n SubscriptionNode, c Credentials) map[string]any {
	s := n.Settings
	p := map[string]any{"name": n.Name, "type": n.Kind, "server": n.Address, "port": clientPort(s), "udp": udpEnabled(s)}
	switch n.Kind {
	case "ss2022":
		p["type"] = "ss"
		p["cipher"] = s.Method
		p["password"] = clientPassword(s, c)
		return p
	case "vmess":
		p["uuid"] = c.UUID
		p["alterId"] = 0
		p["cipher"] = "auto"
		p["servername"] = s.ServerName
	case "trojan":
		p["password"] = c.UUID
		p["sni"] = s.ServerName
	case "vless":
		p["uuid"] = c.UUID
		p["servername"] = s.ServerName
		p["packet-encoding"] = "xudp"
		if s.Flow != "" {
			p["flow"] = clientFlow(s)
		}
		if s.VLESSEncryption {
			p["encryption"] = VLESSClientEncryption(s)
		}
	}
	p["tls"] = s.Security == "tls" || s.Security == "reality"
	p["skip-cert-verify"] = false
	if n.Kind == "vless" && s.Security != "none" {
		p["client-fingerprint"] = "chrome"
	}
	if s.Security == "reality" && s.Reality != nil {
		p["client-fingerprint"] = s.Reality.Fingerprint
		// Keep hybrid key shares compatible with the backend's current REALITY core.
		p["reality-opts"] = map[string]any{"public-key": s.Reality.PublicKey, "short-id": s.Reality.ShortIDs[0], "support-x25519mlkem768": true}
	}
	switch s.Transport {
	case "ws", "httpupgrade":
		p["network"] = "ws"
		opts := map[string]any{"path": s.Path, "headers": map[string]string{"Host": s.ServerName}}
		if s.Transport == "httpupgrade" {
			opts["v2ray-http-upgrade"] = true
		}
		p["ws-opts"] = opts
	case "grpc":
		p["network"] = "grpc"
		p["grpc-opts"] = map[string]any{"grpc-service-name": s.ServiceName}
	case "xhttp":
		p["network"] = "xhttp"
		p["xhttp-opts"] = map[string]any{"path": s.Path, "host": s.ServerName, "mode": s.XHTTPMode}
	}
	return p
}
func clashConfig(nodes, real []SubscriptionNode, c Credentials) map[string]any {
	proxies := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		proxies = append(proxies, clashProxy(n, c))
	}
	names := make([]string, 0, len(real))
	for _, n := range real {
		names = append(names, n.Name)
	}
	groups := []map[string]any{}
	if len(names) == 0 {
		groups = append(groups, map[string]any{"name": "节点选择", "type": "select", "proxies": []string{"REJECT"}})
	} else {
		groups = append(groups, map[string]any{"name": "节点选择", "type": "select", "proxies": append([]string{"自动选择"}, names...)}, map[string]any{"name": "自动选择", "type": "url-test", "proxies": names, "url": "https://www.gstatic.com/generate_204", "interval": 600})
	}
	return map[string]any{"mixed-port": 10808, "allow-lan": false, "bind-address": "127.0.0.1", "mode": "rule", "log-level": "warning", "proxies": proxies, "proxy-groups": groups, "rules": []string{"MATCH,节点选择"}}
}

func singboxProxy(n SubscriptionNode, c Credentials) map[string]any {
	s := n.Settings
	p := map[string]any{"type": n.Kind, "tag": n.Name, "server": n.Address, "server_port": clientPort(s)}
	if !udpEnabled(s) {
		p["network"] = "tcp"
	}
	switch n.Kind {
	case "ss2022":
		p["type"] = "shadowsocks"
		p["method"] = s.Method
		p["password"] = clientPassword(s, c)
		return p
	case "trojan":
		p["password"] = c.UUID
	case "vmess":
		p["uuid"] = c.UUID
		p["security"] = "auto"
		p["alter_id"] = 0
		p["packet_encoding"] = "xudp"
	case "vless":
		p["uuid"] = c.UUID
		p["packet_encoding"] = "xudp"
		if s.Flow != "" {
			p["flow"] = s.Flow
		}
	}
	if s.Security == "tls" || s.Security == "reality" {
		tls := map[string]any{"enabled": true, "server_name": s.ServerName, "insecure": false}
		if n.Kind == "vless" {
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": "chrome"}
		}
		if s.Security == "reality" && s.Reality != nil {
			tls["utls"] = map[string]any{"enabled": true, "fingerprint": s.Reality.Fingerprint}
			tls["reality"] = map[string]any{"enabled": true, "public_key": s.Reality.PublicKey, "short_id": s.Reality.ShortIDs[0]}
		}
		p["tls"] = tls
	}
	switch s.Transport {
	case "ws":
		p["transport"] = map[string]any{"type": "ws", "path": s.Path, "headers": map[string]string{"Host": s.ServerName}}
	case "httpupgrade":
		p["transport"] = map[string]any{"type": "httpupgrade", "path": s.Path, "host": s.ServerName}
	case "grpc":
		p["transport"] = map[string]any{"type": "grpc", "service_name": s.ServiceName}
	}
	return p
}
func singboxConfig(nodes, real []SubscriptionNode, c Credentials) map[string]any {
	outbounds := make([]map[string]any, 0, len(nodes)+2)
	route := map[string]any{"default_domain_resolver": "local"}
	if len(real) > 0 {
		names := make([]string, 0, len(real))
		for _, n := range real {
			names = append(names, n.Name)
		}
		outbounds = append(outbounds, map[string]any{"type": "selector", "tag": "select", "outbounds": append([]string{"auto"}, names...)}, map[string]any{"type": "urltest", "tag": "auto", "outbounds": names, "url": "https://www.gstatic.com/generate_204", "interval": "10m"})
		route["final"] = "select"
	} else {
		route["rules"] = []map[string]any{{"action": "reject"}}
	}
	for _, n := range nodes {
		outbounds = append(outbounds, singboxProxy(n, c))
	}
	return map[string]any{"log": map[string]any{"level": "warn"}, "dns": map[string]any{"servers": []map[string]any{{"type": "local", "tag": "local"}}}, "inbounds": []map[string]any{{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 10808}}, "outbounds": outbounds, "route": route}
}

// V2RayJson follows SSPanel's V2Fly JSON V5 output, rather than aliasing the
// incompatible Xray profile-array format. Protocol-specific protobuf fields are
// intentionally kept distinct (notably SS2022's user PSK and identity PSKs).
func v2rayProxy(n SubscriptionNode, c Credentials) map[string]any {
	s := n.Settings
	settings := map[string]any{"address": n.Address, "port": clientPort(s)}
	p := map[string]any{"protocol": n.Kind, "tag": n.Name, "settings": settings}
	switch n.Kind {
	case "ss2022":
		p["protocol"] = "shadowsocks2022"
		settings["method"] = s.Method
		settings["psk"] = SS2022UserKey(c.Password, s.Method)
		settings["ipsk"] = []string{s.ServerKey}
		return p
	case "vmess":
		settings["uuid"] = c.UUID
	case "trojan":
		settings["password"] = c.UUID
	}
	stream := map[string]any{"transport": s.Transport}
	switch s.Transport {
	case "ws":
		stream["transportSettings"] = map[string]any{"path": s.Path, "header": []map[string]string{{"key": "Host", "value": s.ServerName}}}
	case "grpc":
		stream["transportSettings"] = map[string]any{"service_name": s.ServiceName}
	case "httpupgrade":
		stream["transportSettings"] = map[string]any{"host": s.ServerName, "path": s.Path}
	}
	if s.Security == "tls" {
		stream["security"] = "tls"
		stream["securitySettings"] = map[string]any{"server_name": s.ServerName}
	}
	p["streamSettings"] = stream
	return p
}
func v2rayConfig(nodes []SubscriptionNode, c Credentials) map[string]any {
	outbounds := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		outbounds = append(outbounds, v2rayProxy(n, c))
	}
	if len(outbounds) == 0 {
		outbounds = append(outbounds, map[string]any{"protocol": "blackhole", "tag": "reject", "settings": map[string]any{}})
	}
	return map[string]any{"inbounds": []map[string]any{{"protocol": "socks", "tag": "socks", "listen": "127.0.0.1", "port": 10808, "settings": map[string]any{"udpEnabled": true, "address": "127.0.0.1"}}}, "outbounds": outbounds}
}
