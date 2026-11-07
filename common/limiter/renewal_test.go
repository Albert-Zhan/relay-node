package limiter

import (
	"context"
	"testing"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/alicebob/miniredis/v2"
)

func renewalFixture(t *testing.T, policy string, grace int) (*InboundInfo, *miniredis.Miniredis, func() int) {
	t.Helper()
	store := miniredis.RunT(t)
	l := New()
	t.Cleanup(func() { l.Close() })
	users := []api.UserInfo{{UID: 1, Email: "user", DeviceLimit: 1}}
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
	if allowed, err := info.lease(context.Background(), userKey("node", api.UserInfo{UID: 1, Email: "user"}), "192.0.2.2", 1); err != nil || !allowed {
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
	v.Method = "2022-blake3-aes-128-gcm"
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
