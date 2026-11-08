package controller

import (
	"fmt"

	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"

	"github.com/Albert-Zhan/relay-node/api"
)

// OutboundBuilder build freedom outbound config for addOutbound
func OutboundBuilder(config *Config, nodeInfo *api.NodeInfo, tag string) (*core.OutboundHandlerConfig, error) {
	outboundDetourConfig := &conf.OutboundDetourConfig{}
	outboundDetourConfig.Protocol = "freedom"
	outboundDetourConfig.Tag = tag

	// SendThrough setting
	if config.SendIP != "" {
		outboundDetourConfig.SendThrough = &config.SendIP
	}

	// Freedom Protocol setting
	domainStrategy := config.DNSType
	if domainStrategy == "" {
		domainStrategy = "AsIs"
	}
	proxySetting := &conf.FreedomConfig{
		DomainStrategy: domainStrategy,
	}
	if config.AllowPrivateIP {
		proxySetting.FinalRules = []*conf.FreedomFinalRuleConfig{{Action: "allow"}}
	}
	if err := marshalSettings(&outboundDetourConfig.Settings, proxySetting); err != nil {
		return nil, fmt.Errorf("marshal proxy %s config failed: %s", nodeInfo.NodeType, err)
	}
	return outboundDetourConfig.Build()
}
