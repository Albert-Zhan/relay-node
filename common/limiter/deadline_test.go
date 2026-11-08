package limiter

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestRedisHandshakeHonorsAdmissionDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() { defer wg.Done(); <-stop; conn.Close() }()
		}
	}()
	t.Cleanup(func() { listener.Close(); close(stop); wg.Wait() })
	l := New()
	defer l.Close()
	users := []api.UserInfo{{UID: 1, Email: "user", DeviceLimit: 1}}
	config := &GlobalDeviceLimitConfig{Enable: true, RedisAddr: listener.Addr().String(), Timeout: 2, Expiry: 60, FailClosed: true}
	if err := l.AddInboundLimiter("node", 0, &users, config); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err = l.Acquire(ctx, "node", userKey("node", users[0]), "192.0.2.1")
	if err == nil {
		t.Fatal("stalled Redis handshake admitted a connection")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("short admission deadline ignored: %v", elapsed)
	}
	<-ctx.Done() // The socket deadline and context timer can fire in either order.
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("request did not reach its deadline")
	}
	online, err := l.GetOnlineDevice("node")
	if err != nil || len(*online) != 0 {
		t.Fatal("timed-out handshake retained an online device")
	}
}
