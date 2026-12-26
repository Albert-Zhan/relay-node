package relaypanel

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/netip"
	"strings"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/xtls/xray-core/infra/conf"
)

func configurationError(message string) error { return &api.NodeConfigError{Reason: message} }

// Mbps is decimal. Zero means unlimited, so never round a positive
// sub-byte rate down to zero or convert an out-of-range float.
func bytesPerSecond(mbps float64) (uint64, error) {
	if mbps == 0 {
		return 0, nil
	}
	rate := mbps * 125000
	if !(rate >= 1 && rate < 1<<64) {
		return 0, configurationError("RelayPanel node_speedlimit is outside the supported range")
	}
	return uint64(rate), nil
}

// ParseNodeInfo decodes the RelayPanel node payload: sort identifies the
// protocol; type is the panel's appName and must never select a protocol.
func (c *APIClient) ParseNodeInfo(response *NodeInfoResponse) (*api.NodeInfo, error) {
	if response.Sort == nil {
		return nil, configurationError("RelayPanel node response is missing sort; update the panel API")
	}
	var nodeType string
	switch *response.Sort {
	case 1:
		nodeType = "Shadowsocks"
	case 11:
		nodeType = "Vmess"
	case 14:
		nodeType = "Trojan"
	case 15:
		nodeType = "Hysteria2"
	case 18:
		nodeType = "AnyTLS"
	case 0:
		return nil, configurationError("traditional Shadowsocks (sort=0) multi-port nodes are deferred; use SS2022 (sort=1)")
	case 2:
		return nil, configurationError("TUIC (sort=2) is not supported in this version")
	default:
		return nil, configurationError(fmt.Sprintf("unsupported RelayPanel node sort=%d; supported values are 1, 11, 14, 15 and 18", *response.Sort))
	}
	var config CustomConfig
	if err := json.Unmarshal(response.CustomConfig, &config); err != nil {
		return nil, configurationError("invalid RelayPanel custom_config object; check field types and conflicting option aliases")
	}
	port, err := config.listenPort()
	if err != nil {
		return nil, configurationError("RelayPanel custom_config.offset_port_node must be an integer between 1 and 65535")
	}
	limit, err := bytesPerSecond(response.SpeedLimit)
	if err != nil {
		return nil, err
	}
	node := &api.NodeInfo{NodeType: nodeType, Port: port,
		SpeedLimit: limit, Host: config.Host,
		TransportProtocol: strings.ToLower(config.Network), Path: config.Path,
		ServiceName: config.Servicename, Header: config.Header,
		DisableUDP: config.UDP != nil && !*config.UDP}
	if node.TransportProtocol == "" {
		node.TransportProtocol = "tcp"
	}
	security := strings.ToLower(config.Security)
	if config.EnableVless == "1" {
		if nodeType != "Vmess" {
			return nil, configurationError("enable_vless is only valid for RelayPanel sort=11")
		}
		node.NodeType = "Vless"
	}
	node.VlessFlow = config.Flow
	if config.Flow != "" && (node.NodeType != "Vless" || config.Flow != "xtls-rprx-vision") {
		return nil, configurationError("flow requires VLESS and must be xtls-rprx-vision")
	}
	switch security {
	case "", "none":
	case "tls":
		node.EnableTLS = true
	case "reality":
		config.EnableREALITY = true
	case "xtls":
		return nil, configurationError("legacy security=xtls was removed; use TLS or REALITY with xtls-rprx-vision")
	default:
		return nil, configurationError("unsupported RelayPanel security; use none, tls or reality")
	}
	if nodeType == "Trojan" {
		node.EnableTLS = true
	}
	if nodeType == "AnyTLS" {
		if (security != "" && security != "tls") || config.EnableREALITY ||
			(node.TransportProtocol != "tcp" && node.TransportProtocol != "raw") ||
			config.WSOpts != nil || config.GRPCOpts != nil || config.XHTTPOpts != nil || len(config.Header) > 0 {
			return nil, configurationError("AnyTLS requires native TCP/RAW with TLS and no extra transport or header")
		}
		node.EnableTLS, node.AnyTLS = true, config.AnyTLS
	} else if config.AnyTLS != nil {
		return nil, configurationError("anytls options require sort=18")
	}
	if nodeType == "Hysteria2" {
		if (security != "" && security != "tls") || config.EnableREALITY || node.DisableUDP ||
			(config.Network != "" && !strings.EqualFold(config.Network, "hysteria")) {
			return nil, configurationError("Hysteria2 requires QUIC/UDP with TLS")
		}
		opts, err := parseHysteria2(config.Hysteria2, config.PortHopping)
		if err != nil {
			return nil, err
		}
		node.EnableTLS, node.TransportProtocol, node.Hysteria2 = true, "hysteria", opts
	}
	if nodeType == "Shadowsocks" {
		if node.EnableTLS || config.EnableREALITY || node.TransportProtocol != "tcp" {
			return nil, configurationError("SS2022 requires native TCP/UDP without TLS, REALITY or an extra transport")
		}
		length := 0
		switch config.Method {
		case "2022-blake3-aes-128-gcm":
			length = 16
		case "2022-blake3-aes-256-gcm":
			length = 32
		default:
			return nil, configurationError("SS2022 multi-user nodes require 2022-blake3-aes-128-gcm or 2022-blake3-aes-256-gcm")
		}
		key, err := base64.StdEncoding.DecodeString(config.ServerKey)
		if err != nil || len(key) != length {
			return nil, configurationError("SS2022 server_key must be base64 with the key length required by method")
		}
		node.CypherMethod, node.ServerKey = config.Method, config.ServerKey
	}
	switch node.TransportProtocol {
	case "tcp", "raw", "ws", "websocket", "grpc", "httpupgrade", "xhttp", "splithttp":
	case "hysteria":
		if nodeType != "Hysteria2" {
			return nil, configurationError("hysteria transport requires sort=15")
		}
	case "h2", "h3", "http":
		return nil, configurationError("legacy h2/http transport was removed by Xray-core; migrate BOTH panel subscription and node to XHTTP (do not just rename the backend transport)")
	default:
		return nil, configurationError("unsupported RelayPanel transport; use tcp, ws, grpc, httpupgrade or xhttp")
	}
	if (node.TransportProtocol == "ws" || node.TransportProtocol == "websocket") && config.WSOpts != nil {
		if config.WSOpts.Path != nil {
			node.Path = *config.WSOpts.Path
		}
		node.Headers = config.WSOpts.Headers
	}
	if node.TransportProtocol == "grpc" && config.GRPCOpts != nil {
		if config.GRPCOpts.ServiceName != nil {
			node.ServiceName = *config.GRPCOpts.ServiceName
		}
		node.Authority = config.GRPCOpts.Authority
	}
	if config.EnableREALITY {
		if node.NodeType != "Vless" || node.EnableTLS || config.RealityOpts == nil {
			return nil, configurationError("REALITY requires VLESS, reality-opts and no ordinary TLS")
		}
		r := config.RealityOpts
		node.EnableREALITY = true
		node.REALITYConfig = &api.REALITYConfig{Dest: r.Dest, ProxyProtocolVer: r.ProxyProtocolVer,
			ServerNames: r.ServerNames, PrivateKey: r.PrivateKey, MinClientVer: r.MinClientVer,
			MaxClientVer: r.MaxClientVer, MaxTimeDiff: r.MaxTimeDiff, ShortIds: r.ShortIds}
	}
	if config.VlessDecryption != "" && node.NodeType != "Vless" {
		return nil, configurationError("vless_decryption requires VLESS")
	}
	if node.NodeType == "Vless" {
		node.VlessDecryption = config.VlessDecryption
		if node.VlessDecryption == "" {
			node.VlessDecryption = "none"
		}
		if len(node.VlessDecryption) > 8192 {
			return nil, configurationError("VLESS decryption is too long")
		}
		if _, err := (&conf.VLessInboundConfig{Decryption: node.VlessDecryption}).Build(); err != nil {
			return nil, configurationError("invalid VLESS decryption configuration")
		}
	}
	if config.XHTTPOpts != nil {
		if node.TransportProtocol != "xhttp" && node.TransportProtocol != "splithttp" {
			return nil, configurationError("xhttp-opts requires XHTTP transport")
		}
		switch config.XHTTPOpts.Mode {
		case "", "auto", "packet-up", "stream-up", "stream-one":
			node.XHTTPMode = config.XHTTPOpts.Mode
		default:
			return nil, configurationError("unsupported XHTTP mode")
		}
	}
	raw := node.TransportProtocol == "tcp" || node.TransportProtocol == "raw"
	if node.VlessFlow != "" && node.VlessDecryption == "none" && (!raw || (!node.EnableTLS && !node.EnableREALITY)) {
		return nil, configurationError("Vision requires TCP/RAW with TLS or REALITY, or VLESS Encryption")
	}
	if node.EnableREALITY && !raw && node.TransportProtocol != "xhttp" && node.TransportProtocol != "splithttp" && node.TransportProtocol != "grpc" {
		return nil, configurationError("REALITY only supports TCP/RAW, XHTTP and gRPC")
	}
	if len(response.Extensions) > 0 && string(response.Extensions) != "null" {
		var extensions struct {
			RelayNode *struct {
				GeodataVersion     int                       `json:"geodata_version"`
				RoutingVersion     int                       `json:"routing_version"`
				ListenIPVersion    int                       `json:"listen_ip_version"`
				ListenIPv6         string                    `json:"listen_ipv6"`
				ListenIP           string                    `json:"listen_ip"`
				Version            int                       `json:"version"`
				Certificate        *api.CertificateReference `json:"certificate"`
				TrafficVersion     int                       `json:"traffic_version"`
				TrafficTimeVersion int                       `json:"traffic_time_version"`
				StatusVersion      int                       `json:"status_version"`
				ConfigRevision     string                    `json:"config_revision"`
				UsersStatusVersion int                       `json:"users_status_version"`
				AuditStatusVersion int                       `json:"audit_status_version"`
				AuditRulesVersion  int                       `json:"audit_rules_version"`
			} `json:"relay_node"`
		}
		if json.Unmarshal(response.Extensions, &extensions) != nil {
			return nil, configurationError("invalid node extensions")
		}
		if ext := extensions.RelayNode; ext != nil {
			if ext.RoutingVersion < 0 || ext.RoutingVersion > 1 {
				return nil, configurationError("unsupported managed routing version")
			}
			if ext.GeodataVersion < 0 || ext.GeodataVersion > 1 || ext.GeodataVersion == 1 && ext.RoutingVersion != 1 {
				return nil, configurationError("unsupported managed Geo version")
			}
			node.GeodataVersion = ext.GeodataVersion
			node.RoutingVersion = ext.RoutingVersion
			if ext.ListenIPVersion != 0 || ext.ListenIP != "" || ext.ListenIPv6 != "" {
				ip, err := netip.ParseAddr(ext.ListenIP)
				ip6, err6 := netip.ParseAddr(ext.ListenIPv6)
				valid4 := err == nil && ip.Is4() && ip.IsPrivate()
				valid6 := err6 == nil && ip6.Is6() && !ip6.Is4In6() && ip6.Zone() == "" && ip6.IsPrivate()
				switch {
				case ext.ListenIPVersion == 1 && valid4 && ext.ListenIPv6 == "":
					node.ListenIP = ip.String()
				case ext.ListenIPVersion == 2 && valid6 && (ext.ListenIP == "" || valid4):
					node.ListenIPv6 = ip6.String()
					if valid4 {
						node.ListenIP = ip.String()
					}
				default:
					return nil, configurationError("invalid managed tunnel listener version or address family")
				}
			}
			if ext.TrafficTimeVersion < 0 || ext.TrafficTimeVersion > 1 || (ext.TrafficTimeVersion > 0 && ext.TrafficVersion != 1) {
				return nil, configurationError("unsupported traffic time extension")
			}
			node.TrafficTimeVersion = ext.TrafficTimeVersion
			if ext.Version != 1 || ext.TrafficVersion < 0 || ext.TrafficVersion > 1 || ext.StatusVersion < 0 || ext.StatusVersion > 1 {
				return nil, configurationError("unsupported runtime extension")
			}
			if ext.AuditStatusVersion < 0 || ext.AuditStatusVersion > 1 {
				return nil, configurationError("unsupported audit status extension")
			}
			if ext.UsersStatusVersion < 0 || ext.UsersStatusVersion > 1 {
				return nil, configurationError("unsupported users status extension")
			}
			node.UsersStatusVersion = ext.UsersStatusVersion
			node.AuditStatusVersion = ext.AuditStatusVersion
			if ext.AuditRulesVersion < 0 {
				return nil, configurationError("invalid audit rules extension")
			}
			node.AuditRulesVersion = min(2, ext.AuditRulesVersion)
			node.TrafficVersion, node.StatusVersion, node.ConfigRevision = ext.TrafficVersion, ext.StatusVersion, ext.ConfigRevision
		}
		if ext := extensions.RelayNode; ext != nil && ext.Certificate != nil {
			if ext.Version != 1 || ext.Certificate.Source != "panel" || ext.Certificate.ID == 0 || ext.Certificate.ServerName == "" {
				return nil, configurationError("unsupported or incomplete managed certificate extension")
			}
			if !node.EnableTLS || node.EnableREALITY {
				return nil, configurationError("managed certificates require ordinary TLS")
			}
			if !strings.EqualFold(ext.Certificate.ServerName, node.Host) && node.Host != "" {
				return nil, configurationError("managed certificate server_name does not match TLS host")
			}
			node.Certificate = ext.Certificate
		}
	}
	return node, nil
}
