package controller

import (
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
)

func TestManagedListenerReservations(t *testing.T) {
	c := Controller{config: &Config{ListenIP: "0.0.0.0"}, clientInfo: api.ClientInfo{APIHost: "https://panel.test", NodeID: 1}}
	old := api.NodeInfo{NodeType: "Vless", ListenIP: "10.1.0.2", Port: 443}
	c.nodeInfo = &old
	owner := c.nodeTag()
	c.clientInfo.NodeID++
	other := c.nodeTag()
	if owner == other {
		t.Fatal("different nodes share a tag")
	}
	c.clientInfo.NodeID--
	d := new(mydispatcher.DefaultDispatcher)
	if err := d.ClaimListener(owner, c.listener(&old)); err != nil {
		t.Fatal(err)
	}
	next := old
	next.ListenIP = "10.2.0.2"
	if err := d.ClaimListener(owner, c.listener(&next)); err != nil {
		t.Fatal(err)
	}
	c.nodeInfo = &next
	if c.nodeTag() != owner {
		t.Fatal("tunnel migration changed tag")
	}
	if d.ClaimListener(other, c.listener(&old)) == nil {
		t.Fatal("lost original address during switch")
	}
	d.KeepListener(owner, c.listener(&old))
	if err := d.ClaimListener(other, c.listener(&next)); err != nil {
		t.Fatal("failed switch retained candidate", err)
	}
	for _, tc := range []struct {
		protocol, ip    string
		noUDP, conflict bool
	}{
		{"Vmess", "10.1.0.2", false, true}, {"Vmess", "::ffff:10.1.0.2", false, true},
		{"Trojan", "", false, true}, {"AnyTLS", "10.2.0.2", false, true},
		{"Hysteria2", "10.1.0.2", false, false},
		{"Shadowsocks", "10.1.0.2", true, true},
	} {
		n := api.NodeInfo{NodeType: tc.protocol, ListenIP: tc.ip, Port: 443, DisableUDP: tc.noUDP}
		if err := d.ClaimListener("third", c.listener(&n)); (err != nil) != tc.conflict {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestSS2022ReservesUDPOnlyWhenEnabled(t *testing.T) {
	for _, off := range []bool{false, true} {
		d := new(mydispatcher.DefaultDispatcher)
		c := Controller{config: &Config{ListenIP: "127.0.0.1"}}
		if err := d.ClaimListener("ss", c.listener(&api.NodeInfo{NodeType: "Shadowsocks", Port: 443, DisableUDP: off})); err != nil {
			t.Fatal(err)
		}
		err := d.ClaimListener("hy", c.listener(&api.NodeInfo{NodeType: "Hysteria2", Port: 443}))
		if (err == nil) != off {
			t.Fatalf("disable UDP %v, conflict %v", off, err)
		}
	}
}

func TestManagedPairClaimIsAtomic(t *testing.T) {
	c := Controller{config: &Config{ListenIP: "0.0.0.0"}}
	node := &api.NodeInfo{NodeType: "Hysteria2", Port: 443, ListenIP: "10.0.0.2", ListenIPv6: "fd00::2"}
	d := new(mydispatcher.DefaultDispatcher)
	pair := c.listeners(node)
	if len(pair) != 2 || d.ClaimListener("busy", pair[1]) != nil || d.ClaimListeners("dual", pair...) == nil {
		t.Fatal("missed IPv6 collision")
	}
	if err := d.ClaimListener("free", pair[0]); err != nil {
		t.Fatal("leaked IPv4 reservation", err)
	}
	node.ListenIP = ""
	if got := c.listeners(node); len(got) != 1 || got[0].Address != node.ListenIPv6 {
		t.Fatal("unexpected fallback", got)
	}
}
