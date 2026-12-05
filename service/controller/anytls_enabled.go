//go:build with_anytls

package controller

import (
	"fmt"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/proxy/anytls"
	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
)

func anyTLSAvailable() error { return nil }

// AnyTLS uses the same receiver settings as the native TCP/TLS protocols. Its
// proxy configuration is built locally because Xray's JSON loader is private.
func buildAnyTLSInbound(node *api.NodeInfo, config *conf.InboundDetourConfig) (*core.InboundHandlerConfig, error) {
	settings := &anytls.ServerConfig{DisableUdp: node.DisableUDP}
	if node.AnyTLS != nil {
		settings.PaddingScheme = node.AnyTLS.PaddingScheme
	}
	if err := anytls.ValidateConfig(settings); err != nil {
		return nil, err
	}
	stream, err := config.StreamSetting.Build()
	if err != nil {
		return nil, err
	}
	sniffing, err := config.SniffingConfig.Build()
	if err != nil {
		return nil, err
	}
	receiver := &proxyman.ReceiverConfig{PortList: config.PortList.Build(), StreamSettings: stream, SniffingSettings: sniffing}
	if config.ListenOn != nil {
		if !config.ListenOn.Family().IsIP() && config.ListenOn.Domain() != "localhost" {
			return nil, fmt.Errorf("AnyTLS listen address must be an IP or localhost")
		}
		receiver.Listen = config.ListenOn.Build()
	}
	return &core.InboundHandlerConfig{Tag: config.Tag, ReceiverSettings: serial.ToTypedMessage(receiver), ProxySettings: serial.ToTypedMessage(settings)}, nil
}

func (c *Controller) buildAnyTLSUsers(info []api.UserInfo) ([]*protocol.User, error) {
	users := make([]*protocol.User, len(info))
	seen := map[string]bool{}
	for i, user := range info {
		if user.UUID == "" || seen[user.UUID] {
			return nil, fmt.Errorf("empty or duplicate AnyTLS credential for user %d", user.UID)
		}
		seen[user.UUID] = true
		users[i] = &protocol.User{Email: c.buildUserTag(&user), Account: serial.ToTypedMessage(&anytls.Account{Password: user.UUID})}
	}
	return users, nil
}
