package controller_test

import (
	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/service/controller"
	"github.com/xtls/xray-core/app/proxyman"
	"testing"
)

func TestForwardListenerOverridesWildcardWithoutChangingWANSource(t *testing.T) {
	cfg := &controller.Config{ListenIP: "0.0.0.0", SendIP: "192.0.2.9"}
	node := &api.NodeInfo{ListenIP: "10.200.0.2", NodeType: "Vmess", Port: 8443, TransportProtocol: "tcp"}
	in, err := controller.InboundBuilder(cfg, node, "forward-test")
	if err != nil {
		t.Fatal(err)
	}
	settings, err := in.ReceiverSettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	if settings.(*proxyman.ReceiverConfig).Listen.GetIp() == nil || cfg.SendIP != "192.0.2.9" || cfg.ListenIP != "0.0.0.0" {
		t.Fatal("listener override changed the process configuration")
	}
	got := settings.(*proxyman.ReceiverConfig).Listen.GetIp()
	if len(got) != 4 || got[0] != 10 || got[1] != 200 || got[2] != 0 || got[3] != 2 {
		t.Fatal("inbound did not bind the tunnel address", got)
	}
}
