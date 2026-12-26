package controller

import (
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/outbound"
)

type pairTestHandler struct {
	inbound.Handler
	fail   bool
	closes int
}

func (h *pairTestHandler) Start() error {
	if h.fail {
		return errors.New("bind failed")
	}
	return nil
}

func (h *pairTestHandler) Close() error {
	h.closes++
	return nil
}

func TestPairedInboundRollback(t *testing.T) {
	for _, fail := range []int{0, 1, 2} {
		a, b := &pairTestHandler{fail: fail == 1}, &pairTestHandler{fail: fail == 2}
		p := &pairedInbound{Handler: a, second: b}
		if (p.Start() == nil) != (fail == 0) || fail != 0 && (a.closes != 1 || b.closes != 1) {
			t.Fatal("partial bind", fail)
		}
		if p.Close() != nil || a.closes != 1 || b.closes != 1 {
			t.Fatal("incorrect cleanup", fail)
		}
	}
}

// Exercise real Xray receivers, bypassing panel address validation only
// so that both ends can run on loopback without a WireGuard interface.
func TestDualStackListenerLifecycle(t *testing.T) {
	busy, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	v4 := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	v6 := busy.Addr().String()
	server, err := core.New(&core.Config{App: []*serial.TypedMessage{
		serial.ToTypedMessage(&dispatcher.Config{}),
		serial.ToTypedMessage(&mydispatcher.Config{}),
		serial.ToTypedMessage(&proxyman.InboundConfig{}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	c, _ := recoveryController(t)
	c.server, c.ctx, c.prepared = server, t.Context(), true
	c.ibm = server.GetFeature(inbound.ManagerType()).(inbound.Manager)
	c.obm = server.GetFeature(outbound.ManagerType()).(outbound.Manager)
	c.nodeInfo.ListenIP, c.nodeInfo.Port = "127.0.0.1", uint32(port)
	c.plan, err = c.prepareNode(c.nodeInfo, c.Tag)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ReserveListener(); err != nil {
		t.Fatal(err)
	}
	if err := c.restoreNode(); err != nil {
		t.Fatal(err)
	}
	dial := func(addr string) {
		t.Helper()
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
	}
	next := *c.nodeInfo
	next.ListenIPv6 = "::1"
	c.apiClient = &speedUpdate{node: &next}
	if err := c.nodeInfoMonitor(); err == nil || c.nodeDirty || c.nodeInfo.ListenIPv6 != "" || c.usersError != "" {
		t.Fatalf("failed rollback: err=%v dirty=%v users=%q", err, c.nodeDirty, c.usersError)
	}
	dial(v4)
	busy.Close()
	if err := c.nodeInfoMonitor(); err != nil {
		t.Fatal(err)
	}
	dial(v4)
	dial(v6)
	managers, err := c.userManagers(c.Tag)
	if err != nil || len(managers) != 2 {
		t.Fatal(err, len(managers))
	}
	more := append([]api.UserInfo{}, (*c.userList)...)
	more = append(more, api.UserInfo{UID: 2, UUID: "22222222-2222-4222-8222-222222222222"})
	for _, users := range [][]api.UserInfo{more, {}} {
		c.apiClient = &syncingAPI{fakeAPI: &fakeAPI{}, node: &next, users: &users}
		if err := c.nodeInfoMonitor(); err != nil {
			t.Fatal(err)
		}
		for _, m := range managers {
			if n := len(m.GetUsers(c.ctx)); n != len(users) {
				t.Fatalf("got %d users, want %d", n, len(users))
			}
		}
	}
	only := next
	only.ListenIP = ""
	c.apiClient = &speedUpdate{node: &only}
	if err := c.nodeInfoMonitor(); err != nil {
		t.Fatal(err)
	}
	dial(v6)
	free, err := net.Listen("tcp4", v4)
	if err != nil {
		t.Fatal("IPv4 port still occupied", err)
	}
	free.Close()
}
