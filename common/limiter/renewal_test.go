package limiter

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type renewalPipelineHook struct {
	mu    sync.Mutex
	sizes []int
}

func (*renewalPipelineHook) DialHook(next redis.DialHook) redis.DialHook          { return next }
func (*renewalPipelineHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (h *renewalPipelineHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, commands []redis.Cmder) error {
		size := 0
		for _, command := range commands {
			if command.Name() == "eval" {
				size++
			}
		}
		if size > 0 {
			h.mu.Lock()
			h.sizes = append(h.sizes, size)
			h.mu.Unlock()
		}
		return next(ctx, commands)
	}
}

func TestRenewalBatchesSurviveEmptyScriptCache(t *testing.T) {
	store := miniredis.RunT(t)
	l := New()
	defer l.Close()
	users := make([]api.UserInfo, 260)
	for i := range users {
		users[i] = api.UserInfo{UID: i + 1, DeviceLimit: 1}
	}
	cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 2, Expiry: 3600}
	if err := l.AddInboundLimiter("node", 0, &users, cfg); err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		_, release, err := l.Acquire(context.Background(), "node", userKey("node", user), "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		defer release()
	}
	value, _ := l.InboundInfo.Load("node")
	info := value.(*InboundInfo)
	store.FlushAll()
	// A restart can clear the server-side script cache between two renewals.
	if err := info.redis.ScriptFlush(context.Background()).Err(); err != nil {
		t.Fatal(err)
	}
	hook := new(renewalPipelineHook)
	info.redis.AddHook(hook)
	info.renewLeases(context.Background(), time.Now())
	hook.mu.Lock()
	defer hook.mu.Unlock()
	if fmt.Sprint(hook.sizes) != "[128 128 4]" {
		t.Fatal("unexpected renewal batches", hook.sizes)
	}
	if len(store.Keys()) != len(users) {
		t.Fatal("leases not renewed after restart", len(store.Keys()))
	}
}

func renewalFixture(t *testing.T, policy string, grace int) (*InboundInfo, *miniredis.Miniredis, func() int) {
	t.Helper()
	store := miniredis.RunT(t)
	l := New()
	t.Cleanup(func() { l.Close() })
	users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
	cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 1, Expiry: 60, FailClosed: true,
		LeaseLossPolicy: policy, LeaseLossGrace: grace}
	if err := l.AddInboundLimiter("node", 0, &users, cfg); err != nil {
		t.Fatal(err)
	}
	v, _ := l.InboundInfo.Load("node")
	info := v.(*InboundInfo)
	key := userKey("node", users[0])
	stopped := 0
	var release func()
	_, release, err := l.AcquireWithCancel(context.Background(), "node", key, "192.0.2.1", func() { stopped++; release() })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	store.FlushAll()
	if allowed, err := info.lease(context.Background(), key, "192.0.2.2", 1); err != nil || !allowed {
		t.Fatalf("occupy expired slot: %v %v", allowed, err)
	}
	return info, store, func() int { return stopped }
}

func TestVerifiedLeaseDenialFollowsConfiguredPolicy(t *testing.T) {
	for _, policy := range []string{"", "allow", "disconnect"} {
		t.Run("policy_"+policy, func(t *testing.T) {
			info, _, stopped := renewalFixture(t, policy, 2)
			now := time.Unix(1000, 0)
			info.renewLeases(context.Background(), now)
			info.renewLeases(context.Background(), now.Add(time.Second))
			if stopped() != 0 {
				t.Fatal("connection stopped before grace expired")
			}
			info.renewLeases(context.Background(), now.Add(2*time.Second))
			info.renewLeases(context.Background(), now.Add(3*time.Second))
			want := 0
			if policy == "disconnect" {
				want = 1
			}
			if stopped() != want {
				t.Fatalf("stopped=%d want=%d", stopped(), want)
			}
		})
	}
}

func TestSuccessfulRenewalResetsLeaseLossGrace(t *testing.T) {
	info, store, stopped := renewalFixture(t, "disconnect", 2)
	now := time.Unix(1000, 0)
	info.renewLeases(context.Background(), now)
	store.FlushAll()
	info.renewLeases(context.Background(), now.Add(time.Second))
	store.FlushAll()
	if allowed, err := info.lease(context.Background(), userKey("node", api.UserInfo{UID: 1}), "192.0.2.2", 1); err != nil || !allowed {
		t.Fatal("could not occupy slot")
	}
	info.renewLeases(context.Background(), now.Add(3*time.Second))
	if stopped() != 0 {
		t.Fatal("recovered lease inherited an old grace period")
	}
	info.renewLeases(context.Background(), now.Add(5*time.Second))
	if stopped() != 1 {
		t.Fatal("new lease denial was not enforced")
	}
}

func TestRedisOutageDoesNotMasqueradeAsLeaseDenial(t *testing.T) {
	info, store, stopped := renewalFixture(t, "disconnect", 0)
	store.SetError("injected outage")
	info.renewLeases(context.Background(), time.Unix(1000, 0))
	if stopped() != 0 {
		t.Fatal("transport error revoked an existing session")
	}
	store.SetError("")
	info.renewLeases(context.Background(), time.Unix(1001, 0))
	if stopped() != 1 {
		t.Fatal("verified denial did not revoke the session")
	}
}

func TestLeaseLossConfigValidation(t *testing.T) {
	for _, cfg := range []GlobalDeviceLimitConfig{
		{Enable: true, RedisAddr: "localhost:6379", Timeout: 1, Expiry: 3, LeaseLossPolicy: "invalid"},
		{Enable: true, RedisAddr: "localhost:6379", Timeout: 1, Expiry: 3, LeaseLossGrace: -1},
	} {
		if err := cfg.Validate(); err == nil {
			t.Fatal("invalid lease policy accepted")
		}
	}
}

func TestGlobalIPIdentitySurvivesProtocolCredentialDifferences(t *testing.T) {
	store := miniredis.RunT(t)
	cfg := &GlobalDeviceLimitConfig{Enable: true, Namespace: "panel", RedisAddr: store.Addr(), Timeout: 1, Expiry: 60, FailClosed: true}
	a, b := New(), New()
	defer a.Close()
	defer b.Close()
	u := api.UserInfo{UID: 1, UUID: "uuid", DeviceLimit: 1}
	v := u
	v.Passwd = "derived-ss-key"
	aa, bb := []api.UserInfo{u}, []api.UserInfo{v}
	if err := a.AddInboundLimiter("a", 0, &aa, cfg); err != nil {
		t.Fatal(err)
	}
	if err := b.AddInboundLimiter("b", 0, &bb, cfg); err != nil {
		t.Fatal(err)
	}
	_, release, err := a.Acquire(context.Background(), "a", userKey("a", u), "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, release, err := b.Acquire(context.Background(), "b", userKey("b", v), "192.0.2.2"); err == nil {
		release()
		t.Fatal("protocol credentials split global UID identity")
	}
	_, releaseB, err := b.Acquire(context.Background(), "b", userKey("b", v), "192.0.2.1")
	if err != nil {
		t.Fatal("same IP across protocols rejected", err)
	}
	defer releaseB()
}

type leaseCounter struct {
	renewalPipelineHook
	calls atomic.Int64
}

func (h *leaseCounter) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "evalsha" {
			h.calls.Add(1)
		}
		return next(ctx, cmd)
	}
}

func TestSharedLeaseExpiresAndFollowsPolicy(t *testing.T) {
	store := miniredis.RunT(t)
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, DeviceLimit: 2}}
	if err := l.AddInboundLimiter("a", 0, &users, &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 1, Expiry: 60, FailClosed: true}); err != nil {
		t.Fatal(err)
	}
	v, _ := l.InboundInfo.Load("a")
	info := v.(*InboundInfo)
	hook := new(leaseCounter)
	info.redis.AddHook(hook)
	key := userKey("a", users[0])
	const ip = "192.0.2.1"
	acquire := func() {
		_, release, err := l.Acquire(t.Context(), "a", key, ip)
		if err != nil {
			t.Error(err)
			return
		}
		release()
	}
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(acquire)
	}
	wg.Wait()
	if got := hook.calls.Load(); got != 1 {
		t.Fatalf("same IP produced %d requests", got)
	}
	info.mu.Lock()
	info.devices[key][ip].verifiedUntil = time.Now().Add(-time.Second)
	info.mu.Unlock()
	acquire()
	users[0].DeviceLimit = 1
	if err := l.UpdateInboundLimiter("a", &users); err != nil {
		t.Fatal(err)
	}
	acquire()
	if got := hook.calls.Load(); got != 3 {
		t.Fatal("expiry or policy update reused obsolete lease", got)
	}
	_, release, err := l.Acquire(t.Context(), "a", key, ip)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	store.FlushAll()
	if ok, e := info.lease(t.Context(), key, "192.0.2.2", 1); !ok || e != nil {
		t.Fatal(e)
	}
	info.renewLeases(t.Context(), time.Now())
	if _, stop, err := l.Acquire(t.Context(), "a", key, ip); err == nil {
		stop()
		t.Fatal("denial did not invalidate cached grant")
	}
}
