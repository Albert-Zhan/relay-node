package panel

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/alicebob/miniredis/v2"
)

func TestDeniedRedisLeaseStopsRealVLESSConnection(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, _ := panelAPI(t, port)
	store := miniredis.RunT(t)
	cfg := runtimeConfig(server.URL)
	global := &limiter.GlobalDeviceLimitConfig{Enable: true, Namespace: "lease-policy", RedisAddr: store.Addr(),
		Timeout: 1, Expiry: 3, LeaseLossPolicy: "disconnect"}
	cfg.NodesConfig[0].ControllerConfig.GlobalDeviceLimitConfig = global
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Another node takes the lost Redis lease while the first link stays open.
	store.FlushAll()
	other := limiter.New()
	defer other.Close()
	users := []api.UserInfo{{UID: 1, DeviceLimit: 1}}
	if err := other.AddInboundLimiter("other", 0, &users, global); err != nil {
		t.Fatal(err)
	}
	_, release, err := other.Acquire(context.Background(), "other", api.UserTag("other", users[0]), "192.0.2.2")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("revoked connection returned unexpected data")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("renewal denial did not terminate the real connection")
	}
}

func TestProcessLifetimeCancellationStopsActiveProxy(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	p := NewWithContext(ctx, runtimeConfig(server.URL))
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	p.controllers[0].AdoptTraffic([]api.UserTraffic{{UID: 1, Upload: 1024}})
	requests := state.requests.Load()
	cancel(errors.New("license denied"))
	// Observe the stream before closing the panel. A slow shutdown or reload
	// cannot keep forwarding after its authorization context is cancelled.
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("expired proxy still returned data")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("expired proxy did not close the active connection")
	}
	if err := p.Close(); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if state.requests.Load() != requests {
		t.Fatal("panel received requests during license shutdown")
	}
}
