package limiter

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/xtls/xray-core/common/buf"
	"golang.org/x/time/rate"

	"github.com/XrayR-project/XrayR/api"
)

func TestDeviceReservationsSurviveReports(t *testing.T) {
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, Email: "user", DeviceLimit: 1}}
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
	users := []api.UserInfo{{UID: 1, Email: "one"}, {UID: 2, Email: "two"}}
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
	users := []api.UserInfo{{UID: 1, Email: "same-user", DeviceLimit: 3}}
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
