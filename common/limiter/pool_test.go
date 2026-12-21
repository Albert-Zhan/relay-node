package limiter

import (
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/alicebob/miniredis/v2"
	"golang.org/x/time/rate"
)

func TestSharedPoolAndMachineBandwidth(t *testing.T) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 7, UUID: "test"}}
	addr := miniredis.RunT(t).Addr()
	add := func(tag string, db int) *InboundInfo {
		t.Helper()
		cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: addr, RedisDB: db, Timeout: 1, Expiry: 60, Namespace: tag}
		if err := l.AddInboundLimiter(tag, 0, &users, cfg); err != nil {
			t.Fatal(err)
		}
		v, _ := l.InboundInfo.Load(tag)
		return v.(*InboundInfo)
	}
	a, b, c := add("a", 0), add("b", 0), add("c", 1)
	if a.redis != b.redis || a.redis == c.redis || a.global.Namespace == b.global.Namespace {
		t.Fatal("pool or namespace isolation")
	}
	acquire := func(tag string) *rate.Limiter {
		t.Helper()
		buckets, release, err := l.Acquire(t.Context(), tag, userKey(tag, users[0]), "127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		return buckets[2]
	}
	x, y := acquire("a"), acquire("b")
	l.SetMachineMbps(1)
	if x != y || x.Limit() != 125000 {
		t.Fatal("existing streams did not share the updated budget")
	}
	l.SetMachineMbps(0)
	if x.Limit() != rate.Inf {
		t.Fatal("bandwidth remained capped")
	}
	if err := l.DeleteInboundLimiter("a"); err != nil || l.RedisStatus(t.Context()) != "ok" {
		t.Fatal("closed shared client prematurely", err)
	}
	if err := l.DeleteInboundLimiter("b"); err != nil || b.redis.Ping(t.Context()).Err() == nil {
		t.Fatal("last release did not close pool", err)
	}
	if err := l.DeleteInboundLimiter("c"); err != nil || l.RedisStatus(t.Context()) != "off" {
		t.Fatal("stale pool", err)
	}
}
