// Package controller Package generate the InboundConfig used by add inbound
package controller

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/mylego"
)

// InboundBuilder build Inbound config for different protocol
func InboundBuilder(config *Config, nodeInfo *api.NodeInfo, tag string) (*core.InboundHandlerConfig, error) {
	if len(nodeInfo.Header) > 0 {
		var header struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(nodeInfo.Header, &header); err != nil {
			return nil, fmt.Errorf("invalid transport header: %w", err)
		}
		switch strings.ToLower(header.Type) {
		case "", "none", "http":
		default:
			return nil, fmt.Errorf("legacy transport header removed by Xray-core; use none or http")
		}
	}
	inboundDetourConfig := &conf.InboundDetourConfig{}
	// Build Listen IP address
	listenIP := config.ListenIP
	if nodeInfo.ListenIP != "" {
		listenIP = nodeInfo.ListenIP
	}
	if listenIP != "" {
		ipAddress := net.ParseAddress(listenIP)
		inboundDetourConfig.ListenOn = &conf.Address{Address: ipAddress}
	}

	// Build Port
	portList := &conf.PortList{
		Range: []conf.PortRange{{From: nodeInfo.Port, To: nodeInfo.Port}},
	}
	inboundDetourConfig.PortList = portList
	// Build Tag
	inboundDetourConfig.Tag = tag
	// SniffingConfig
	sniffingConfig := &conf.SniffingConfig{
		Enabled:      true,
		DestOverride: conf.StringList{"http", "tls", "quic", "fakedns"},
	}
	if config.DisableSniffing {
		sniffingConfig.Enabled = false
	}
	inboundDetourConfig.SniffingConfig = sniffingConfig

	var (
		protocol      string
		streamSetting *conf.StreamConfig
	)

	var proxySetting any
	// Build Protocol and Protocol setting
	switch nodeInfo.NodeType {
	case "AnyTLS":
		if err := anyTLSAvailable(); err != nil {
			return nil, err
		}
		if !nodeInfo.EnableTLS || nodeInfo.EnableREALITY ||
			(nodeInfo.TransportProtocol != "tcp" && nodeInfo.TransportProtocol != "raw") ||
			config.CertConfig == nil || config.CertConfig.CertMode == "none" || config.EnableFallback ||
			len(nodeInfo.Header) > 0 {
			return nil, fmt.Errorf("AnyTLS requires TCP/RAW with a TLS certificate; fallback and transport headers are not supported")
		}
	case "Vmess", "Vless":
		if nodeInfo.NodeType == "Vless" {
			protocol = "vless"
			decryption := nodeInfo.VlessDecryption
			if decryption == "" {
				decryption = "none"
			}
			if decryption != "none" && config.EnableFallback {
				return nil, fmt.Errorf("VLESS Encryption cannot be combined with fallback")
			}
			// Enable fallback
			if config.EnableFallback {
				fallbackConfigs, err := buildVlessFallbacks(config.FallBackConfigs)
				if err == nil {
					proxySetting = &conf.VLessInboundConfig{
						Decryption: decryption,
						Fallbacks:  fallbackConfigs,
					}
				} else {
					return nil, err
				}
			} else {
				proxySetting = &conf.VLessInboundConfig{
					Decryption: decryption,
				}
			}
		} else {
			protocol = "vmess"
			proxySetting = &conf.VMessInboundConfig{}
		}
	case "Trojan":
		protocol = "trojan"
		// Enable fallback
		if config.EnableFallback {
			fallbackConfigs, err := buildTrojanFallbacks(config.FallBackConfigs)
			if err == nil {
				proxySetting = &conf.TrojanServerConfig{
					Fallbacks: fallbackConfigs,
				}
			} else {
				return nil, err
			}
		} else {
			proxySetting = &conf.TrojanServerConfig{}
		}
	case "Hysteria2":
		if nodeInfo.Hysteria2 == nil || nodeInfo.TransportProtocol != "hysteria" || !nodeInfo.EnableTLS ||
			nodeInfo.EnableREALITY || nodeInfo.DisableUDP || config.CertConfig == nil || config.CertConfig.CertMode == "none" {
			return nil, fmt.Errorf("Hysteria2 requires a QUIC/UDP listener and a TLS certificate")
		}
		if config.EnableProxyProtocol {
			return nil, fmt.Errorf("Hysteria2 expects UDP forwarding without a PROXY protocol header")
		}
		protocol = "hysteria"
		proxySetting = &conf.HysteriaServerConfig{Version: 2}
	case "Shadowsocks":
		protocol = "shadowsocks"
		cipher := strings.ToLower(nodeInfo.CypherMethod)
		keyBytes := 0
		switch cipher {
		case "2022-blake3-aes-128-gcm":
			keyBytes = 16
		case "2022-blake3-aes-256-gcm":
			keyBytes = 32
		default:
			return nil, fmt.Errorf("Shadowsocks nodes require SS2022 AES-128 or AES-256")
		}

		ssConfig := &conf.ShadowsocksServerConfig{
			Cipher:   cipher,
			Password: nodeInfo.ServerKey, // shadowsocks2022 shareKey
		}

		// The core needs an initial SS2022 user; real users are installed separately.
		b := make([]byte, keyBytes)
		if _, err := rand.Read(b); err != nil {
			return nil, fmt.Errorf("generate initial SS2022 user: %w", err)
		}
		ssConfig.Users = append(ssConfig.Users, &conf.ShadowsocksUserConfig{Password: base64.StdEncoding.EncodeToString(b)})

		ssConfig.NetworkList = &conf.NetworkList{"tcp"}
		if !nodeInfo.DisableUDP {
			*ssConfig.NetworkList = append(*ssConfig.NetworkList, "udp")
		}
		proxySetting = ssConfig

	default:
		return nil, fmt.Errorf("unsupported node type: %s", nodeInfo.NodeType)
	}

	if nodeInfo.NodeType != "AnyTLS" {
		if err := marshalSettings(&inboundDetourConfig.Settings, proxySetting); err != nil {
			return nil, fmt.Errorf("marshal proxy %s config failed: %s", nodeInfo.NodeType, err)
		}
		inboundDetourConfig.Protocol = protocol
	}

	// Build streamSettings
	streamSetting = new(conf.StreamConfig)
	transportProtocol := conf.TransportProtocol(nodeInfo.TransportProtocol)
	networkType, err := transportProtocol.Build()
	if err != nil {
		return nil, fmt.Errorf("convert TransportProtocol failed: %s", err)
	}

	switch networkType {
	case "tcp":
		tcpSetting := &conf.TCPConfig{
			AcceptProxyProtocol: config.EnableProxyProtocol,
			HeaderConfig:        []byte(nodeInfo.Header),
		}
		streamSetting.TCPSettings = tcpSetting
	case "websocket":
		headers := make(map[string]string)
		for name, value := range nodeInfo.Headers {
			headers[name] = value
		}
		host := nodeInfo.Host
		for name, value := range headers {
			if strings.EqualFold(name, "Host") {
				host = value
				delete(headers, name)
			}
		}
		wsSettings := &conf.WebSocketConfig{
			AcceptProxyProtocol: config.EnableProxyProtocol,
			Host:                host,
			Path:                nodeInfo.Path,
			Headers:             headers,
		}
		streamSetting.WSSettings = wsSettings
	case "grpc":
		grpcSettings := &conf.GRPCConfig{
			ServiceName: nodeInfo.ServiceName,
			Authority:   nodeInfo.Authority,
		}
		streamSetting.GRPCSettings = grpcSettings
	case "httpupgrade":
		httpupgradeSettings := &conf.HttpUpgradeConfig{
			Headers:             nodeInfo.Headers,
			Path:                nodeInfo.Path,
			Host:                nodeInfo.Host,
			AcceptProxyProtocol: config.EnableProxyProtocol,
		}
		streamSetting.HTTPUPGRADESettings = httpupgradeSettings
	case "hysteria":
		h := nodeInfo.Hysteria2
		if h == nil {
			return nil, fmt.Errorf("hysteria transport requires Hysteria2 settings")
		}
		streamSetting.HysteriaSettings = &conf.HysteriaConfig{Version: 2, UdpIdleTimeout: h.UDPIdleTimeout}
		streamSetting.FinalMask = &conf.FinalMask{QuicParams: &conf.QuicParamsConfig{Congestion: h.Congestion}}
		if h.Salamander != "" {
			mask := conf.Mask{Type: "salamander"}
			if err := marshalSettings(&mask.Settings, &conf.Salamander{Password: h.Salamander}); err != nil {
				return nil, fmt.Errorf("invalid Hysteria2 Salamander settings")
			}
			streamSetting.FinalMask.Udp = []conf.Mask{mask}
		}
	case "splithttp", "xhttp":
		splithttpSetting := &conf.SplitHTTPConfig{
			Path: nodeInfo.Path,
			Host: nodeInfo.Host,
			Mode: nodeInfo.XHTTPMode,
		}
		streamSetting.SplitHTTPSettings = splithttpSetting
	}
	streamSetting.Network = &transportProtocol

	// Build TLS and REALITY settings
	var isREALITY bool
	if nodeInfo.EnableREALITY && nodeInfo.REALITYConfig != nil {
		isREALITY = true
		streamSetting.Security = "reality"
		r := nodeInfo.REALITYConfig
		destination, _ := json.Marshal(r.Dest)
		streamSetting.REALITYSettings = &conf.REALITYConfig{
			Dest: destination, Xver: r.ProxyProtocolVer, ServerNames: r.ServerNames,
			PrivateKey: r.PrivateKey, MinClientVer: r.MinClientVer, MaxClientVer: r.MaxClientVer,
			MaxTimeDiff: r.MaxTimeDiff, ShortIds: r.ShortIds,
		}
	}

	if !isREALITY && nodeInfo.EnableTLS && config.CertConfig == nil {
		return nil, fmt.Errorf("TLS node requires CertConfig")
	}
	if !isREALITY && nodeInfo.EnableTLS && config.CertConfig.CertMode != "none" {
		streamSetting.Security = "tls"
		certFile, keyFile, err := getCertFile(config.CertConfig)
		if err != nil {
			return nil, err
		}
		tlsSettings := &conf.TLSConfig{
			RejectUnknownSNI: config.CertConfig.RejectUnknownSni,
		}
		certificate, err := os.ReadFile(certFile)
		if err != nil {
			return nil, fmt.Errorf("read TLS certificate: %w", err)
		}
		key, err := os.ReadFile(keyFile)
		if err != nil {
			return nil, fmt.Errorf("read TLS key: %w", err)
		}
		if _, err := tls.X509KeyPair(certificate, key); err != nil {
			return nil, fmt.Errorf("invalid TLS certificate/key pair: %w", err)
		}
		// The pinned core's background certificate/OCSP updater races with TLS
		// handshakes. Keep each listener immutable; certMonitor owns rotation.
		tlsSettings.Certs = append(tlsSettings.Certs, &conf.TLSCertConfig{
			CertStr: strings.Split(string(certificate), "\n"), KeyStr: strings.Split(string(key), "\n"), OneTimeLoading: true,
		})
		streamSetting.TLSSettings = tlsSettings
	}

	// Support ProxyProtocol for any transport protocol
	if networkType != "tcp" && networkType != "ws" && config.EnableProxyProtocol {
		sockoptConfig := &conf.SocketConfig{
			AcceptProxyProtocol: config.EnableProxyProtocol,
		}
		streamSetting.SocketSettings = sockoptConfig
	}
	inboundDetourConfig.StreamSetting = streamSetting

	if nodeInfo.NodeType == "AnyTLS" {
		return buildAnyTLSInbound(nodeInfo, inboundDetourConfig)
	}
	return inboundDetourConfig.Build()
}

func getCertFile(certConfig *mylego.CertConfig) (certFile string, keyFile string, err error) {
	switch certConfig.CertMode {
	case "file":
		if certConfig.CertFile == "" || certConfig.KeyFile == "" {
			return "", "", fmt.Errorf("cert file path or key file path not exist")
		}
		return certConfig.CertFile, certConfig.KeyFile, nil
	case "dns":
		lego, err := mylego.New(certConfig)
		if err != nil {
			return "", "", err
		}
		certPath, keyPath, err := lego.DNSCert()
		if err != nil {
			return "", "", err
		}
		return certPath, keyPath, err
	case "http", "tls":
		lego, err := mylego.New(certConfig)
		if err != nil {
			return "", "", err
		}
		certPath, keyPath, err := lego.HTTPCert()
		if err != nil {
			return "", "", err
		}
		return certPath, keyPath, err
	default:
		return "", "", fmt.Errorf("unsupported certmode: %s", certConfig.CertMode)
	}
}

func buildVlessFallbacks(fallbackConfigs []*FallBackConfig) ([]*conf.VLessInboundFallback, error) {
	if fallbackConfigs == nil {
		return nil, fmt.Errorf("you must provide FallBackConfigs")
	}

	vlessFallBacks := make([]*conf.VLessInboundFallback, len(fallbackConfigs))
	for i, c := range fallbackConfigs {

		if c.Dest == "" {
			return nil, fmt.Errorf("dest is required for fallback failed")
		}

		dest, err := json.Marshal(c.Dest)
		if err != nil {
			return nil, fmt.Errorf("marshal dest %s config failed: %s", dest, err)
		}
		vlessFallBacks[i] = &conf.VLessInboundFallback{
			Name: c.SNI,
			Alpn: c.Alpn,
			Path: c.Path,
			Dest: dest,
			Xver: c.ProxyProtocolVer,
		}
	}
	return vlessFallBacks, nil
}

func buildTrojanFallbacks(fallbackConfigs []*FallBackConfig) ([]*conf.TrojanInboundFallback, error) {
	if fallbackConfigs == nil {
		return nil, fmt.Errorf("you must provide FallBackConfigs")
	}

	trojanFallBacks := make([]*conf.TrojanInboundFallback, len(fallbackConfigs))
	for i, c := range fallbackConfigs {

		if c.Dest == "" {
			return nil, fmt.Errorf("dest is required for fallback failed")
		}

		dest, err := json.Marshal(c.Dest)
		if err != nil {
			return nil, fmt.Errorf("marshal dest %s config failed: %s", dest, err)
		}
		trojanFallBacks[i] = &conf.TrojanInboundFallback{
			Name: c.SNI,
			Alpn: c.Alpn,
			Path: c.Path,
			Dest: dest,
			Xver: c.ProxyProtocolVer,
		}
	}
	return trojanFallBacks, nil
}
