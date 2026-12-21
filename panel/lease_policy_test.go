package panel

import (
	"context"
	"errors"
	"net"
	"os"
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
	cfg := fixtureConfig(t, server)
	global := &limiter.GlobalDeviceLimitConfig{Enable: true, Namespace: "lease-policy", RedisAddr: store.Addr(),
		Timeout: 1, Expiry: 3, LeaseLossPolicy: "disconnect"}
	cfg.Machine.ControllerConfig.GlobalDeviceLimitConfig = global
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
	p := NewWithContext(ctx, fixtureConfig(t, server))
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

// A restored node must still obey the original grant. Revocation stops HTTP
// reporting but must leave unsent usage available to the next authorized run.
func TestLicenseRevocationAfterRollbackPreservesTraffic(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	srv, state := panelAPI(t, port)
	cfg := fixtureConfig(t, srv)
	cfg.StateDir = t.TempDir()
	active, revoke := context.WithCancelCause(t.Context())
	defer revoke(nil)
	p := NewWithContext(active, cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	occupied := echo.Addr().(*net.TCPAddr).Port
	state.port.Store(int32(occupied))
	cfg.ConnectionConfig = &ConnectionConfig{Handshake: 9}
	if err := p.Reload(cfg); err == nil || !p.Running {
		t.Fatal("failed activation did not restore the original listener")
	}
	conn, err := dialVLESS(t, port, occupied)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	revoke(errors.New("license expired"))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("restored listener did not stop forwarding on grant expiry", err)
	}
	// Use a distinct UID so startup traffic cannot satisfy the assertion.
	p.controllers[0].AdoptTraffic([]api.UserTraffic{{UID: 42, Upload: 1024}})
	if err := p.Close(); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	reported := func() int64 {
		state.mu.Lock()
		defer state.mu.Unlock()
		var total int64
		for _, row := range state.reports {
			if row.UID == 42 {
				total += row.Upload
			}
		}
		return total
	}
	if reported() != 0 {
		t.Fatal("revoked node reported pending traffic")
	}
	state.port.Store(int32(port))
	next := NewWithContext(t.Context(), cfg)
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	eventually(t, func() bool { return reported() == 1024 })
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	if reported() != 1024 {
		t.Fatal("pending traffic reported more than once")
	}
}
