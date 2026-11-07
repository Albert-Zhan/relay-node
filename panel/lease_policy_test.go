package panel

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/common/limiter"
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
	users := []api.UserInfo{{UID: 1, Email: testUUID + "@v2board.user", DeviceLimit: 1}}
	if err := other.AddInboundLimiter("other", 0, &users, global); err != nil {
		t.Fatal(err)
	}
	_, release, err := other.Acquire(context.Background(), "other", "other|"+users[0].Email+"|1", "192.0.2.2")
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
