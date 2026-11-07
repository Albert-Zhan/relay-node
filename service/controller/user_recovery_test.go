package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/app/mydispatcher"
	"github.com/XrayR-project/XrayR/common/limiter"
	"github.com/XrayR-project/XrayR/common/rule"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/proxy"
)

type recoveryUsers struct {
	proxy.Inbound
	proxy.UserManager
	users       map[string]*protocol.MemoryUser
	failAdds    int
	failRemoves int
}

func (m *recoveryUsers) AddUser(_ context.Context, u *protocol.MemoryUser) error {
	if m.failAdds > 0 {
		m.failAdds--
		return errors.New("injected add failure")
	}
	m.users[u.Email] = u
	return nil
}

func (m *recoveryUsers) RemoveUser(_ context.Context, email string) error {
	if m.failRemoves > 0 {
		m.failRemoves--
		return errors.New("injected remove failure")
	}
	if _, ok := m.users[email]; !ok {
		return errors.New("user not found")
	}
	delete(m.users, email)
	return nil
}

type recoveryInbound struct {
	inbound.Handler
	p proxy.Inbound
}

func (h *recoveryInbound) GetInbound() proxy.Inbound { return h.p }

type recoveryInboundManager struct {
	inbound.Manager
	h inbound.Handler
}

func (m *recoveryInboundManager) GetHandler(context.Context, string) (inbound.Handler, error) {
	return m.h, nil
}

func recoveryController(t *testing.T) (*Controller, *recoveryUsers) {
	t.Helper()
	c, _, _ := trafficController(t)
	users := []api.UserInfo{{UID: 1, Email: "user", UUID: "11111111-1111-4111-8111-111111111111"}}
	c.userList, c.nodeInfo = &users, &api.NodeInfo{NodeType: "Vless", Port: 12345}
	c.limitedUsers, c.warnedUsers = make(map[api.UserInfo]LimitInfo), make(map[api.UserInfo]int)
	c.dispatcher = &mydispatcher.DefaultDispatcher{Limiter: limiter.New(), RuleManager: rule.New()}
	t.Cleanup(func() { c.dispatcher.Limiter.Close() })
	if err := c.AddInboundLimiter(c.Tag, 0, c.userList, nil); err != nil {
		t.Fatal(err)
	}
	key := c.buildUserTag(&users[0])
	m := &recoveryUsers{users: map[string]*protocol.MemoryUser{key: {Email: key}}}
	c.ibm = &recoveryInboundManager{h: &recoveryInbound{p: m}}
	return c, m
}

func TestUserRollbackFailureRepairsCachedAccountsBeforePanelRequests(t *testing.T) {
	c, m := recoveryController(t)
	next := append([]api.UserInfo(nil), (*c.userList)...)
	next[0].UUID = "22222222-2222-4222-8222-222222222222"
	m.failAdds = 2 // Both the new account and restoration fail.
	if err := c.syncUsers(&next); err == nil {
		t.Fatal("expected update failure")
	}
	if !c.nodeDirty || len(m.users) != 0 {
		t.Fatal("failed rollback was not scheduled for recovery")
	}
	// fakeAPI returns no node: recovery must finish before this bad panel response.
	if err := c.nodeInfoMonitor(); err == nil {
		t.Fatal("expected invalid panel response")
	}
	if c.nodeDirty || len(m.users) != 1 {
		t.Fatal("cached account was not repaired before contacting the panel")
	}
	if (*c.userList)[0].UUID == next[0].UUID {
		t.Fatal("failed update changed the cached credentials")
	}
}

func TestSuccessfulUserRollbackDoesNotRebuildNode(t *testing.T) {
	c, m := recoveryController(t)
	next := append([]api.UserInfo(nil), (*c.userList)...)
	next[0].UUID = "22222222-2222-4222-8222-222222222222"
	m.failAdds = 1
	if err := c.syncUsers(&next); err == nil {
		t.Fatal("expected update failure")
	}
	if c.nodeDirty || len(m.users) != 1 {
		t.Fatal("successful rollback should preserve the running node")
	}
}

func TestPartialAddCleanupFailureSchedulesRecovery(t *testing.T) {
	c, m := recoveryController(t)
	users := []api.UserInfo{{UID: 2, Email: "second", UUID: "22222222-2222-4222-8222-222222222222"}}
	built, err := c.protocolUsers(&users, c.nodeInfo)
	if err != nil {
		t.Fatal(err)
	}
	m.failRemoves = 1
	if err := c.addUsers(append(built, nil), c.Tag); err == nil {
		t.Fatal("expected partial add failure")
	}
	if !c.nodeDirty {
		t.Fatal("failed cleanup did not schedule node repair")
	}
}
