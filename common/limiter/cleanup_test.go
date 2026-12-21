package limiter

import (
	"context"
	"fmt"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/alicebob/miniredis/v2"
)

func TestRemovingNeverConnectedUsersReclaimsBuckets(t *testing.T) {
	l := New()
	defer l.Close()
	users := make([]api.UserInfo, 1000)
	keys := make([]string, len(users))
	for i := range users {
		users[i] = api.UserInfo{UID: i + 1, UUID: fmt.Sprint(i)}
		keys[i] = userKey("node", users[i])
	}
	if err := l.AddInboundLimiter("node", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	l.RemoveUsers("node", keys)
	l.GetOnlineDevice("node")
	v, _ := l.InboundInfo.Load("node")
	info := v.(*InboundInfo)
	if len(info.buckets) != 0 || len(info.users) != 0 {
		t.Fatal("removed idle users retained rate buckets")
	}
}

func TestRemovedActiveBucketIsSharedUntilRelease(t *testing.T) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, SpeedLimit: 1000}}
	if err := l.AddInboundLimiter("node", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	key := userKey("node", users[0])
	buckets, release, err := l.Acquire(context.Background(), "node", key, "192.0.2.1")
	if err != nil {
		t.Fatal(err)
	}
	l.RemoveUsers("node", []string{key})
	users[0].SpeedLimit = 42
	if err := l.UpdateInboundLimiter("node", &users); err != nil {
		t.Fatal(err)
	}
	if buckets[1].Limit() != 42 {
		t.Fatal("active connection lost the shared bucket during user replacement")
	}
	l.RemoveUsers("node", []string{key})
	release()
	v, _ := l.InboundInfo.Load("node")
	info := v.(*InboundInfo)
	if len(info.buckets) != 0 {
		t.Fatal("inactive retired bucket was not reclaimed")
	}
	online, err := l.GetOnlineDevice("node")
	if err != nil || len(*online) != 1 {
		t.Fatal("bucket cleanup discarded recent online history")
	}
}

func TestRemovingPendingUserDefersBucketCleanup(t *testing.T) {
	store := miniredis.RunT(t)
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
	cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 5, Expiry: 60}
	if err := l.AddInboundLimiter("node", 0, &users, cfg); err != nil {
		t.Fatal(err)
	}
	v, _ := l.InboundInfo.Load("node")
	info := v.(*InboundInfo)
	started := make(chan struct{})
	info.redis.AddHook(blockedAdmission{started: started})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	key := userKey("node", users[0])
	done := make(chan error, 1)
	go func() { _, _, err := l.Acquire(ctx, "node", key, "192.0.2.1"); done <- err }()
	<-started
	l.RemoveUsers("node", []string{key})
	info.mu.Lock()
	retained := info.buckets[key] != nil
	info.mu.Unlock()
	if !retained {
		t.Fatal("pending admission lost its bucket")
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled admission succeeded")
	}
	if len(info.buckets) != 0 {
		t.Fatal("cancelled retired admission retained its bucket")
	}
}

func BenchmarkAdmissionWithRecentIPs(b *testing.B) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
	if err := l.AddInboundLimiter("node", 0, &users, nil); err != nil {
		b.Fatal(err)
	}
	key := userKey("node", users[0])
	acquire := func(ip string) {
		_, release, err := l.Acquire(b.Context(), "node", key, ip)
		if err != nil {
			b.Fatal(err)
		}
		release()
	}
	for i := range 1000 {
		acquire(fmt.Sprintf("2001:db8::%x", i))
	}
	b.ReportAllocs()
	for b.Loop() {
		acquire("192.0.2.1")
	}
}
