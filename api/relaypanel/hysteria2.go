package relaypanel

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"

	"github.com/Albert-Zhan/relay-node/api"
)

type portHopping struct {
	Enabled               bool           `json:"enabled"`
	AutoConfigureFirewall bool           `json:"autoConfigureFirewall"`
	Ports                 jsontext.Value `json:"ports"`
	Interval              jsontext.Value `json:"interval"`
}

func parseHysteria2(data jsontext.Value, hop *portHopping) (*api.Hysteria2Config, error) {
	var opts struct {
		Version        int   `json:"version"`
		UDPIdleTimeout int64 `json:"udpIdleTimeout"`
		Masquerade     struct {
			Type string `json:"type"`
		} `json:"masquerade"`
		FinalMask struct {
			TCP []jsontext.Value `json:"tcp"`
			UDP []struct {
				Type     string `json:"type"`
				Settings struct {
					Password string `json:"password"`
				} `json:"settings"`
			} `json:"udp"`
			QUICParams struct {
				Congestion string `json:"congestion"`
			} `json:"quicParams"`
		} `json:"finalmask"`
		PortHopping *portHopping `json:"portHopping"`
	}
	if len(data) == 0 || json.Unmarshal(data, &opts, json.RejectUnknownMembers(true)) != nil || opts.Version != 2 {
		return nil, configurationError("sort=15 requires a supported hysteria2 object with version=2")
	}
	if hop == nil {
		hop = opts.PortHopping
	}
	if hop != nil && hop.Enabled {
		return nil, configurationError("managed Hysteria2 requires a single UDP port")
	}
	result := &api.Hysteria2Config{UDPIdleTimeout: opts.UDPIdleTimeout, Congestion: opts.FinalMask.QUICParams.Congestion}
	if result.UDPIdleTimeout == 0 {
		result.UDPIdleTimeout = 60
	}
	if result.UDPIdleTimeout < 2 || result.UDPIdleTimeout > 600 {
		return nil, configurationError("Hysteria2 udpIdleTimeout must be between 2 and 600 seconds")
	}
	if result.Congestion == "" {
		result.Congestion = "bbr"
	}
	if result.Congestion != "bbr" && result.Congestion != "reno" {
		return nil, configurationError("managed Hysteria2 supports bbr and reno congestion control")
	}
	if opts.Masquerade.Type != "" && opts.Masquerade.Type != "404" {
		return nil, configurationError("managed Hysteria2 supports 404 masquerade")
	}
	if len(opts.FinalMask.TCP) != 0 || len(opts.FinalMask.UDP) > 1 {
		return nil, configurationError("managed Hysteria2 supports one optional UDP Salamander mask")
	}
	for _, mask := range opts.FinalMask.UDP {
		password := mask.Settings.Password
		if mask.Type != "salamander" || password == "" || len(password) > 256 || strings.ContainsAny(password, "\x00\r\n") {
			return nil, configurationError("invalid Hysteria2 Salamander configuration")
		}
		result.Salamander = password
	}
	return result, nil
}
