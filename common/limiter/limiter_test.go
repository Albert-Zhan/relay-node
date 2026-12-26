package limiter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/xtls/xray-core/common/buf"
	"golang.org/x/time/rate"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestDeviceReservationsSurviveReports(t *testing.T) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
	if err := l.AddInboundLimiter("node", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	key := userKey("node", users[0])
	_, release1, err := l.Acquire(context.Background(), "node", key, "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	_, release2, err := l.Acquire(context.Background(), "node", key, "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := l.GetOnlineDevice("node")
		if err != nil || len(*got) != 1 {
			t.Fatalf("snapshot: %v %v", got, err)
		}
	}
	release1()
	if _, _, err := l.Acquire(context.Background(), "node", key, "2.2.2.2"); err == nil {
		t.Fatal("active IP reservation lost")
	}
	release2()
	release2()
	_, release3, err := l.Acquire(context.Background(), "node", key, "2.2.2.2")
	if err != nil {
		t.Fatal(err)
	}
	release3()
}

func TestNodeBucketSharedAndActiveUserLimitUpdated(t *testing.T) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1}, {UID: 2}}
	l.AddInboundLimiter("node", 1000, &users, nil)
	a, ra, _ := l.Acquire(context.Background(), "node", userKey("node", users[0]), "one")
	defer ra()
	b, rb, _ := l.Acquire(context.Background(), "node", userKey("node", users[1]), "two")
	defer rb()
	if a[0] != b[0] || a[1] == b[1] {
		t.Fatal("node bandwidth bucket is not shared")
	}
	users[0].SpeedLimit = 42
	if err := l.UpdateInboundLimiter("node", &users); err != nil {
		t.Fatal(err)
	}
	if a[1].Limit() != 42 {
		t.Fatal("active connection kept an obsolete user limit")
	}
}

func TestOnlineSnapshotSortsCopiesDuringAdmissions(t *testing.T) {
	l := New()
	defer l.Close()
	users := make([]api.UserInfo, 128)
	for i := range users {
		users[i] = api.UserInfo{UID: i + 1}
	}
	if err := l.AddInboundLimiter("node", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	for _, user := range users {
		_, release, err := l.Acquire(context.Background(), "node", userKey("node", user), "192.0.2.1")
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 200 {
			rows, err := l.GetOnlineDevice("node")
			if err != nil {
				t.Error(err)
				return
			}
			for i := 1; i < len(*rows); i++ {
				a, b := (*rows)[i-1], (*rows)[i]
				if a.UID > b.UID || a.UID == b.UID && a.IP >= b.IP {
					t.Error("online snapshot was unsorted or duplicated")
					return
				}
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 200 {
			u := users[i%len(users)]
			u.SpeedLimit = uint64(i%2) * 1000
			one := []api.UserInfo{u}
			if err := l.UpdateInboundLimiter("node", &one); err != nil {
				t.Error(err)
				return
			}
			_, release, err := l.Acquire(context.Background(), "node", userKey("node", u), "192.0.2.2")
			if err != nil {
				t.Error(err)
				return
			}
			release()
		}
	}()
	wg.Wait()
}

type recordingWriter struct{ bytes int }

func (w *recordingWriter) WriteMultiBuffer(mb buf.MultiBuffer) error {
	w.bytes += int(mb.Len())
	buf.ReleaseMulti(mb)
	return nil
}

func TestOversizedBufferCannotBypassLimit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	out := new(recordingWriter)
	w := NewWriter(ctx, out, rate.NewLimiter(1, 2))
	if err := w.WriteMultiBuffer(buf.MergeBytes(nil, []byte("123"))); err == nil {
		t.Fatal("oversized write bypassed limiter")
	}
	if out.bytes != 0 {
		t.Fatal("data written after limiter failure")
	}
}

func TestLargeBufferIsSplitForWait(t *testing.T) {
	out := new(recordingWriter)
	w := NewWriter(context.Background(), out, rate.NewLimiter(1000000, 8))
	if err := w.WriteMultiBuffer(buf.MergeBytes(nil, make([]byte, 1024))); err != nil {
		t.Fatal(err)
	}
	if out.bytes != 1024 {
		t.Fatal(out.bytes)
	}
}

func TestRedisAdmissionIsAtomicAcrossNodes(t *testing.T) {
	store := miniredis.RunT(t)
	cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 1, Expiry: 60, Namespace: "test"}
	limits := []*Limiter{New(), New()}
	users := []api.UserInfo{{UID: 1, DeviceLimit: 3}}
	for i, l := range limits {
		t.Cleanup(func() { l.Close() })
		if err := l.AddInboundLimiter(fmt.Sprint(i), 0, &users, cfg); err != nil {
			t.Fatal(err)
		}
	}
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			node := fmt.Sprint(i % 2)
			_, release, err := limits[i%2].Acquire(context.Background(), node, userKey(node, users[0]), fmt.Sprintf("192.0.2.%d", i))
			if err == nil {
				accepted.Add(1)
				release()
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 3 {
		t.Fatalf("admitted %d distinct IPs, want 3", accepted.Load())
	}
}

func TestRejectedAdmissionDoesNotChangeOnlineSnapshot(t *testing.T) {
	for _, recent := range []bool{false, true} {
		t.Run(fmt.Sprintf("previously_seen_%v", recent), func(t *testing.T) {
			store := miniredis.RunT(t)
			cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 1, Expiry: 60, Namespace: "snapshot"}
			users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
			a, b := New(), New()
			defer a.Close()
			defer b.Close()
			for tag, l := range map[string]*Limiter{"a": a, "b": b} {
				if err := l.AddInboundLimiter(tag, 0, &users, cfg); err != nil {
					t.Fatal(err)
				}
			}
			_, release, err := a.Acquire(context.Background(), "a", userKey("a", users[0]), "192.0.2.1")
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			value, _ := b.InboundInfo.Load("b")
			info := value.(*InboundInfo)
			key := userKey("b", users[0])
			seen := time.Now().Add(-time.Minute)
			if recent {
				info.devices[key] = map[string]*device{"192.0.2.2": {uid: 1, lastSeen: seen}}
			}
			if _, _, err := b.Acquire(context.Background(), "b", key, "192.0.2.2"); err == nil {
				t.Fatal("global limit not enforced")
			}
			online, err := b.GetOnlineDevice("b")
			if err != nil {
				t.Fatal(err)
			}
			if recent {
				if len(*online) != 1 || !info.devices[key]["192.0.2.2"].lastSeen.Equal(seen) {
					t.Fatalf("recent snapshot changed: %v", online)
				}
			} else if len(*online) != 0 || len(info.devices) != 0 {
				t.Fatalf("rejected reservation leaked: %v", online)
			}
		})
	}
}

type blockedAdmission struct{ started chan struct{} }

func (h blockedAdmission) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h blockedAdmission) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h blockedAdmission) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		close(h.started)
		<-ctx.Done()
		return ctx.Err()
	}
}

func TestPendingAdmissionIsReservedButNotReported(t *testing.T) {
	store := miniredis.RunT(t)
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
	cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 5, Expiry: 60}
	if err := l.AddInboundLimiter("node", 0, &users, cfg); err != nil {
		t.Fatal(err)
	}
	value, _ := l.InboundInfo.Load("node")
	info := value.(*InboundInfo)
	started := make(chan struct{})
	info.redis.AddHook(blockedAdmission{started: started})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	key := userKey("node", users[0])
	go func() { _, _, err := l.Acquire(ctx, "node", key, "192.0.2.1"); done <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("admission did not start")
	}
	online, err := l.GetOnlineDevice("node")
	if err != nil || len(*online) != 0 {
		t.Fatalf("pending IP reported online: %v %v", online, err)
	}
	if _, _, err := l.Acquire(context.Background(), "node", key, "192.0.2.2"); err == nil {
		t.Fatal("pending reservation did not enforce local limit")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	if len(info.devices) != 0 {
		t.Fatal("cancelled reservation leaked")
	}
}

func TestRedisFailureOnlineSnapshotFollowsAdmissionPolicy(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail_closed_%v", closed), func(t *testing.T) {
			store := miniredis.RunT(t)
			store.SetError("injected Redis error")
			l := New()
			defer l.Close()
			users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
			cfg := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: store.Addr(), Timeout: 1, Expiry: 60, FailClosed: closed}
			if err := l.AddInboundLimiter("node", 0, &users, cfg); err != nil {
				t.Fatal(err)
			}
			_, release, err := l.Acquire(context.Background(), "node", userKey("node", users[0]), "192.0.2.1")
			if closed && err == nil || !closed && err != nil {
				t.Fatalf("unexpected admission: %v", err)
			}
			if release != nil {
				defer release()
			}
			online, err := l.GetOnlineDevice("node")
			want := 1
			if closed {
				want = 0
			}
			if err != nil || len(*online) != want {
				t.Fatalf("snapshot: %v %v", online, err)
			}
		})
	}
}

func TestOnlineSnapshotDeduplicatesRotatedCredentials(t *testing.T) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 4, UUID: "old"}}
	if err := l.AddInboundLimiter("node", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	acquire := func(ip string) {
		t.Helper()
		_, release, err := l.Acquire(t.Context(), "node", userKey("node", users[0]), ip)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	acquire("192.0.2.1")
	l.RemoveUsers("node", []string{userKey("node", users[0])})
	users[0].UUID = "new"
	if err := l.UpdateInboundLimiter("node", &users); err != nil {
		t.Fatal(err)
	}
	acquire("::ffff:192.0.2.1")
	acquire("2001:db8::1")
	got, err := l.GetOnlineDevice("node")
	want := []api.OnlineUser{{UID: 4, IP: "192.0.2.1"}, {UID: 4, IP: "2001:db8::1"}}
	if err != nil || !slices.Equal(*got, want) {
		t.Fatal(got, err)
	}
}
