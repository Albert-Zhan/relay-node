package controller

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	_ "github.com/Albert-Zhan/relay-node/cmd/distro/all"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/Albert-Zhan/relay-node/common/rule"
	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/proxyman"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/proxy"
	"golang.org/x/time/rate"
)

func TestLimitChangesKeepAccountsAndActiveBuckets(t *testing.T) {
	for _, tc := range []struct {
		name    string
		speed   uint64
		devices int
	}{
		{"speed", 42, 0}, {"devices", 0, 1}, {"both", 42, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, manager := recoveryController(t)
			old := (*c.userList)[0]
			key := c.buildUserTag(&old)
			account := manager.users[key]
			buckets, release, err := c.dispatcher.Limiter.Acquire(context.Background(), c.Tag, key, "192.0.2.1")
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			manager.failAdds, manager.failRemoves = 1, 1
			c.limitedUsers[old] = LimitInfo{end: 1}
			c.warnedUsers[old] = 1
			next := append([]api.UserInfo(nil), (*c.userList)...)
			next[0].SpeedLimit, next[0].DeviceLimit = tc.speed, tc.devices
			if err := c.syncUsers(&next); err != nil {
				t.Fatal(err)
			}
			if manager.users[key] != account || manager.failAdds != 1 || manager.failRemoves != 1 {
				t.Fatal("limit-only update rebuilt an account")
			}
			want := rate.Inf
			if tc.speed > 0 {
				want = rate.Limit(tc.speed)
			}
			if buckets[1].Limit() != want {
				t.Fatal("live connection lost the shared bucket", buckets[1].Limit())
			}
			if tc.devices > 0 {
				if _, stop, err := c.dispatcher.Limiter.Acquire(context.Background(), c.Tag, key, "192.0.2.2"); err == nil {
					stop()
					t.Fatal("new device limit was not applied")
				}
			}
			if len(c.limitedUsers) != 0 || len(c.warnedUsers) != 0 || (*c.userList)[0] != next[0] {
				t.Fatal("policy snapshot or automatic-limit state was stale")
			}
		})
	}
}

func TestFailedMixedUpdateDoesNotApplyNewLimits(t *testing.T) {
	c, manager := recoveryController(t)
	old := (*c.userList)[0]
	key := c.buildUserTag(&old)
	buckets, release, err := c.dispatcher.Limiter.Acquire(context.Background(), c.Tag, key, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	next := append([]api.UserInfo(nil), (*c.userList)...)
	next[0].SpeedLimit = 42
	next = append(next, api.UserInfo{UID: 2, UUID: "22222222-2222-4222-8222-222222222222"})
	manager.failAdds = 1
	if err := c.syncUsers(&next); err == nil {
		t.Fatal("core failure was hidden")
	}
	if (*c.userList)[0] != old || buckets[1].Limit() != rate.Inf || len(manager.users) != 1 {
		t.Fatal("failed account update partially applied limits")
	}
}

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
	c.logger = log.NewEntry(log.New())
	c.Tag = c.nodeTag()
	users := []api.UserInfo{{UID: 1, UUID: "11111111-1111-4111-8111-111111111111"}}
	c.userList, c.nodeInfo = &users, &api.NodeInfo{NodeType: "Vless", TransportProtocol: "tcp", Port: 12345}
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
	// Inject only the failing mutation. Exercise the actual cached handler
	// rebuild on a fresh core without opening a network socket.
	server, err := core.New(&core.Config{App: []*serial.TypedMessage{
		serial.ToTypedMessage(&dispatcher.Config{}),
		serial.ToTypedMessage(&mydispatcher.Config{}),
		serial.ToTypedMessage(&proxyman.InboundConfig{}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	c.server = server
	c.ibm = server.GetFeature(inbound.ManagerType()).(inbound.Manager)
	c.obm = server.GetFeature(outbound.ManagerType()).(outbound.Manager)
	c.plan, err = c.prepareNode(c.nodeInfo, c.Tag)
	if err != nil {
		t.Fatal(err)
	}
	// fakeAPI returns no node: recovery must finish before this bad panel response.
	if err := c.nodeInfoMonitor(); err == nil {
		t.Fatal("expected invalid panel response")
	}
	handler, err := c.ibm.GetHandler(t.Context(), c.Tag)
	if err != nil {
		t.Fatal(err)
	}
	users := handler.(proxy.GetInbound).GetInbound().(proxy.UserManager).GetUsers(t.Context())
	if c.nodeDirty || len(users) != 1 || users[0].Email != c.buildUserTag(&(*c.userList)[0]) {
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
	users := []api.UserInfo{{UID: 2, UUID: "22222222-2222-4222-8222-222222222222"}}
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

func BenchmarkCompareUserList(b *testing.B) {
	old := make([]api.UserInfo, 10000)
	for i := range old {
		old[i] = api.UserInfo{UID: i + 1, UUID: "11111111-1111-4111-8111-111111111111"}
	}
	for _, change := range []string{"unchanged", "oneLimit"} {
		b.Run(change, func(b *testing.B) {
			next := append([]api.UserInfo(nil), old...)
			if change == "oneLimit" {
				next[len(next)-1].DeviceLimit = 2
			}
			b.ReportAllocs()
			for b.Loop() {
				compareUserList(&old, &next)
			}
		})
	}
}

func TestCompareUserListReorderRotationAndLimits(t *testing.T) {
	old := []api.UserInfo{{UID: 1, UUID: "a"}, {UID: 2, UUID: "b"}, {UID: 3, UUID: "c"}, {UID: 4, UUID: "d"}}
	next := []api.UserInfo{{UID: 4, UUID: "d"}, {UID: 5, UUID: "e"}, {UID: 2, UUID: "b", SpeedLimit: 123}, {UID: 1, UUID: "new"}}
	deleted, added, limits := compareUserList(&old, &next)
	if !slices.Equal(deleted, []api.UserInfo{old[0], old[2]}) || !slices.Equal(added, []api.UserInfo{next[1], next[3]}) || !slices.Equal(limits, []userLimitChange{{before: old[1], after: next[2]}}) {
		t.Fatalf("unexpected diff: removed %d, added %d, limits %d", len(deleted), len(added), len(limits))
	}
}
