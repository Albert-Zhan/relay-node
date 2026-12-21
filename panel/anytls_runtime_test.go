package panel

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"regexp"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/alicebob/miniredis/v2"

	anytls "github.com/anytls/sing-anytls"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/proxy"
)

func anyTLSPanel(t *testing.T, udp bool, options ...func(*Config)) (*Panel, *mockState, *Config, func(string) *anytls.Client, *atomic.Int32) {
	t.Helper()
	port := availablePort(t)
	server, state := panelAPI(t, port)
	state.overrides.Store(map[string]any{"sort": 18, "enable_vless": false, "network": "tcp", "security": "tls", "udp": udp})
	leaf := serveTestCertificate(t, state)
	cfg := fixtureConfig(t, server)
	cfg.Machine.ControllerConfig.UpdatePeriodic = 1
	for _, option := range options {
		option(cfg)
	}
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	dials := new(atomic.Int32)
	return p, state, cfg, func(password string) *anytls.Client {
		return anyTLSClient(t, port, roots, password, nil, dials)
	}, dials
}

func anyTLSClient(t *testing.T, port int, roots *x509.CertPool, password string, local *net.TCPAddr, dials *atomic.Int32) *anytls.Client {
	t.Helper()
	c, err := anytls.NewClient(t.Context(), anytls.ClientConfig{Password: password, Logger: logger.NOP(), DialOut: func(ctx context.Context) (net.Conn, error) {
		dials.Add(1)
		dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: time.Second, LocalAddr: local}, Config: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
		return dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func anyTLSRoundTrip(t *testing.T, client *anytls.Client, destination M.Socksaddr, payload []byte) net.Conn {
	t.Helper()
	conn, err := client.CreateProxy(t.Context(), destination)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write(payload); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		conn.Close()
		t.Fatal("AnyTLS corrupted payload")
	}
	return conn
}

// Publish the rule through the panel so subsequent polls cannot clear it.
// An empty account probes readiness without recording a detection.
func waitForPanelBlock(t *testing.T, p *Panel, state *mockState, pattern, target string) {
	t.Helper()
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	tag := p.controllers[0].Tag
	state.rulePattern.Store(&pattern)
	eventually(t, func() bool {
		return manager.RuleManager.DetectConnection(tag, target, target, "", "")
	})
}

func TestAnyTLSTCPReuseRulesAndAccounting(t *testing.T) {
	p, state, _, newClient, dials := anyTLSPanel(t, true)
	echo := echoServer(t)
	destination := M.SocksaddrFromNet(echo.Addr())
	client := newClient(testUUID)
	payload := bytes.Repeat([]byte("anytls"), 22000) // exceeds the uint16 frame limit
	for range 2 {
		anyTLSRoundTrip(t, client, destination, payload).Close()
	}
	if dials.Load() != 1 {
		t.Fatalf("TLS session was not reused: %d dials", dials.Load())
	}
	waitForPanelBlock(t, p, state, `127\.0\.0\.1`, "tcp:"+echo.Addr().String())
	blocked, err := client.CreateProxy(t.Context(), destination)
	if err == nil {
		blocked.SetDeadline(time.Now().Add(time.Second))
		blocked.Write([]byte("blocked"))
		_, err = blocked.Read(make([]byte, 7))
		blocked.Close()
	}
	if err == nil {
		t.Fatal("AnyTLS bypassed node destination rules")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("blocked destination timed out instead of being rejected")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	var up, down int64
	for _, row := range state.reports {
		up += row.Upload
		down += row.Download
	}
	if up < int64(2*len(payload)) || down != int64(2*len(payload)) {
		t.Fatalf("incorrect AnyTLS traffic: up=%d down=%d", up, down)
	}
}

func anyTLSUDPEcho(t *testing.T) net.PacketConn {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buffer := make([]byte, 65535)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			conn.WriteTo(buffer[:n], from)
		}
	}()
	t.Cleanup(func() { conn.Close(); <-done })
	return conn
}

func TestAnyTLSUDPOverTCP(t *testing.T) {
	for _, connect := range []bool{false, true} {
		t.Run(map[bool]string{false: "multiple_targets", true: "connected"}[connect], func(t *testing.T) {
			_, _, _, newClient, _ := anyTLSPanel(t, true)
			client := newClient(testUUID)
			first, second := anyTLSUDPEcho(t), anyTLSUDPEcho(t)
			stream, err := client.CreateProxy(t.Context(), uot.RequestDestination(uot.Version))
			if err != nil {
				t.Fatal(err)
			}
			stream.SetDeadline(time.Now().Add(3 * time.Second))
			udp, err := (&uot.Client{}).DialConn(stream, connect, M.SocksaddrFromNet(first.LocalAddr()))
			if err != nil {
				t.Fatal(err)
			}
			defer udp.Close()
			for _, target := range []net.Addr{first.LocalAddr(), second.LocalAddr()} {
				if connect {
					target = first.LocalAddr()
				}
				payload := bytes.Repeat([]byte("u"), 8192) // the pinned core's UDP limit
				if _, err := udp.WriteTo(payload, target); err != nil {
					t.Fatal(err)
				}
				buffer := make([]byte, 65535)
				n, from, err := udp.ReadFrom(buffer)
				if err != nil || !bytes.Equal(buffer[:n], payload) || from.String() != target.String() {
					t.Fatalf("UoT response: bytes=%d from=%v err=%v", n, from, err)
				}
			}
		})
	}
}

func TestAnyTLSOversizedUDPIsNotTruncated(t *testing.T) {
	_, _, _, newClient, _ := anyTLSPanel(t, true)
	sink, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	stream, err := newClient(testUUID).CreateProxy(t.Context(), uot.RequestDestination(uot.Version))
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(3 * time.Second))
	udp, err := (&uot.Client{}).DialConn(stream, false, M.SocksaddrFromNet(sink.LocalAddr()))
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	if _, err = udp.WriteTo(make([]byte, 8193), sink.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if _, _, err = udp.ReadFrom(make([]byte, 1)); err == nil {
		t.Fatal("unexpected packet")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("oversized flow hung")
	}
	sink.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, _, err := sink.ReadFrom(make([]byte, 8193)); err == nil {
		t.Fatal("oversized packet reached destination")
	}
}

func TestAnyTLSRejectsWrongPasswordAndDisabledUDP(t *testing.T) {
	_, _, _, newClient, _ := anyTLSPanel(t, false)
	echo := echoServer(t)
	for _, tc := range []struct {
		name, password string
		target         M.Socksaddr
	}{
		{"wrong_password", "wrong-password", M.SocksaddrFromNet(echo.Addr())},
		{"disabled_udp", testUUID, uot.RequestDestination(uot.Version)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, err := newClient(tc.password).CreateProxy(t.Context(), tc.target)
			if err == nil {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(time.Second))
				conn.Write([]byte("ping"))
				_, err = conn.Read(make([]byte, 4))
			}
			if err == nil {
				t.Fatal("invalid AnyTLS request was accepted")
			}
			if e, ok := err.(net.Error); ok && e.Timeout() {
				t.Fatal("invalid request was not rejected promptly")
			}
		})
	}
}

func TestAnyTLSUOTCannotBypassRulesWithSecondDestination(t *testing.T) {
	p, state, _, newClient, _ := anyTLSPanel(t, true)
	first := anyTLSUDPEcho(t)
	forbidden, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer forbidden.Close()
	addr := forbidden.LocalAddr().String()
	waitForPanelBlock(t, p, state, regexp.QuoteMeta(addr)+"$", "udp:"+addr)
	stream, err := newClient(testUUID).CreateProxy(t.Context(), uot.RequestDestination(uot.Version))
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(8 * time.Second))
	udp, err := (&uot.Client{}).DialConn(stream, false, M.SocksaddrFromNet(first.LocalAddr()))
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	if _, err := udp.WriteTo([]byte("ok"), first.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 64)
	if n, _, err := udp.ReadFrom(buffer); err != nil || string(buffer[:n]) != "ok" {
		t.Fatal("allowed UoT destination failed", err)
	}
	udp.WriteTo([]byte("must-not-arrive"), forbidden.LocalAddr())
	forbidden.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := forbidden.ReadFrom(buffer); err == nil {
		t.Fatal("second UoT destination bypassed node rules")
	}
	// A closed route must be discarded. The same UoT session should retry
	// through the current policy after the administrator lifts the block.
	state.rulePattern.Store(nil)
	p.controllers[0].Refresh()
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	eventually(t, func() bool {
		return !manager.RuleManager.DetectConnection(p.controllers[0].Tag, "udp:"+addr, "udp:"+addr, "", "")
	})
	if _, err := udp.WriteTo([]byte("retry"), forbidden.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	forbidden.SetReadDeadline(time.Now().Add(time.Second))
	if n, _, err := forbidden.ReadFrom(buffer); err != nil || string(buffer[:n]) != "retry" {
		t.Fatalf("retired UDP route not re-evaluated: %v", err)
	}
	if _, err := udp.WriteTo([]byte("live"), first.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if n, _, err := udp.ReadFrom(buffer); err != nil || string(buffer[:n]) != "live" {
		t.Fatalf("unrelated UDP flow failed: %v", err)
	}

}

func TestAnyTLSReloadPauseAndRevoke(t *testing.T) {
	p, state, cfg, newClient, _ := anyTLSPanel(t, true)
	echo := echoServer(t)
	target := M.SocksaddrFromNet(echo.Addr())
	conn := anyTLSRoundTrip(t, newClient(testUUID), target, []byte("before"))
	if err := p.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("live")); err != nil {
		t.Fatal(err)
	}
	var answer [4]byte
	if _, err := io.ReadFull(conn, answer[:]); err != nil || string(answer[:]) != "live" {
		t.Fatal("unchanged configuration interrupted AnyTLS", err)
	}
	conn.Close()
	client := newClient(testUUID)
	live := anyTLSRoundTrip(t, client, target, []byte("after"))
	defer live.Close()
	c := p.controllers[0]
	// RemoveUser must close the authenticated TLS session, including its pool.
	ibm := p.Server.GetFeature(inbound.ManagerType()).(inbound.Manager)
	handler, err := ibm.GetHandler(t.Context(), c.Tag)
	if err != nil {
		t.Fatal(err)
	}
	users := handler.(proxy.GetInbound).GetInbound().(proxy.UserManager)
	if err := users.RemoveUser(t.Context(), users.GetUsers(t.Context())[0].Email); err != nil {
		t.Fatal(err)
	}
	live.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := live.Read(make([]byte, 1)); err == nil {
		t.Fatal("revocation retained an authenticated AnyTLS session")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("revoked AnyTLS session was not closed")
	}
	if err := p.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	state.disabled.Store(true)
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(state.port.Load())))
	eventually(t, func() bool {
		probe, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err != nil {
			return true
		}
		probe.Close()
		return false
	})
	state.disabled.Store(false)
	resumed := newClient(testUUID)
	eventually(t, func() bool {
		probe, err := resumed.CreateProxy(t.Context(), target)
		if err != nil {
			return false
		}
		defer probe.Close()
		probe.SetDeadline(time.Now().Add(300 * time.Millisecond))
		if _, err := probe.Write([]byte("ping")); err != nil {
			return false
		}
		buffer := make([]byte, 4)
		_, err = io.ReadFull(probe, buffer)
		return err == nil && string(buffer) == "ping"
	})
}

func TestAnyTLSLiveBandwidthLimits(t *testing.T) {
	p, state, _, client, _ := anyTLSPanel(t, true)
	live := anyTLSRoundTrip(t, client(testUUID), M.SocksaddrFromNet(echoServer(t).Addr()), []byte("hello"))
	defer live.Close()
	tag := p.controllers[0].Tag
	key := api.UserTag(tag, api.UserInfo{UID: 1, UUID: testUUID})
	limits := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher).Limiter
	for i, setting := range []*atomic.Int32{&state.nodeKbps, &state.userKbps} {
		state.nodeKbps.Store(0)
		setting.Store(32)
		p.controllers[0].Refresh()
		eventually(t, func() bool {
			buckets, release, err := limits.Acquire(t.Context(), tag, key, "127.0.0.1")
			if err != nil {
				return false
			}
			defer release()
			return buckets[i].Limit() == 4000 && buckets[1-i].Limit() > 4000
		})
		// 6000 bytes round trip through one shared 4000 B/s bucket with a 4000-byte burst.
		payload := bytes.Repeat([]byte("a"), 3000)
		live.SetDeadline(time.Now().Add(4 * time.Second))
		start := time.Now()
		if _, err := live.Write(payload); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(live, payload); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
			t.Fatalf("limit %d bypassed on live stream: %v", i, elapsed)
		}
	}
}

func TestAnyTLSIPAndConnectionAdmission(t *testing.T) {
	p, state, _, client, _ := anyTLSPanel(t, true)
	target := M.SocksaddrFromNet(echoServer(t).Addr())
	first := anyTLSRoundTrip(t, client(testUUID), target, []byte("hello"))
	defer first.Close()
	dispatcher := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	online, err := dispatcher.Limiter.GetOnlineDevice(p.controllers[0].Tag)
	if err != nil || len(*online) != 1 || (*online)[0] != (api.OnlineUser{UID: 1, IP: "127.0.0.1"}) {
		t.Fatalf("wrong source attribution: %v %v", online, err)
	}
	// Same IP can open another session unless a user connection cap applies.
	anyTLSRoundTrip(t, client(testUUID), target, []byte("same IP")).Close()
	dispatcher.SetLimits(api.ConnectionLimits{MaxUserConnections: 1})
	expectAnyTLSRejected(t, client(testUUID), target)
	dispatcher.SetLimits(api.ConnectionLimits{})
	certs := x509.NewCertPool()
	if !certs.AppendCertsFromPEM([]byte(state.bundle.Load().Fullchain)) {
		t.Fatal("invalid test certificate")
	}
	local := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2)}
	probe, err := net.ListenTCP("tcp4", local)
	if err != nil {
		t.Skip("second loopback address unavailable")
	}
	probe.Close()
	other := func() *anytls.Client {
		return anyTLSClient(t, int(state.port.Load()), certs, testUUID, local, new(atomic.Int32))
	}
	expectAnyTLSRejected(t, other(), target)
	first.Close()
	eventually(t, func() bool {
		return !dispatcher.Limiter.HasActiveUser(p.controllers[0].Tag, api.UserTag(p.controllers[0].Tag, api.UserInfo{UID: 1, UUID: testUUID}))
	})
	anyTLSRoundTrip(t, other(), target, []byte("released")).Close()
}

func expectAnyTLSRejected(t *testing.T, client *anytls.Client, target M.Socksaddr) {
	t.Helper()
	c, err := client.CreateProxy(t.Context(), target)
	if err == nil {
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		if _, err = c.Write([]byte("blocked")); err == nil {
			_, err = c.Read(make([]byte, 1))
		}
	}
	if err == nil {
		t.Fatal("unexpected forwarding")
	}
	if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("admission hung")
	}
}

func TestAnyTLSRedisLeaseRevocation(t *testing.T) {
	store := miniredis.RunT(t)
	global := &limiter.GlobalDeviceLimitConfig{Enable: true, Namespace: "anytls-test", RedisAddr: store.Addr(), Timeout: 1, Expiry: 3, LeaseLossPolicy: "disconnect", FailClosed: true}
	_, _, _, client, _ := anyTLSPanel(t, true, func(cfg *Config) { cfg.Machine.ControllerConfig.GlobalDeviceLimitConfig = global })
	live := anyTLSRoundTrip(t, client(testUUID), M.SocksaddrFromNet(echoServer(t).Addr()), []byte("lease"))
	defer live.Close()
	other := limiter.New()
	defer other.Close()
	users := []api.UserInfo{{UID: 1, UUID: testUUID, DeviceLimit: 1}}
	if err := other.AddInboundLimiter("sibling", 0, &users, global); err != nil {
		t.Fatal(err)
	}
	acquire := func() (func(), error) {
		_, release, err := other.Acquire(t.Context(), "sibling", api.UserTag("sibling", users[0]), "192.0.2.1")
		return release, err
	}
	if release, err := acquire(); err == nil {
		release()
		t.Fatal("second IP acquired a global lease")
	}
	store.FlushAll()
	release, err := acquire()
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	live.SetReadDeadline(time.Now().Add(4 * time.Second))
	if _, err := live.Read(make([]byte, 1)); err == nil {
		t.Fatal("unexpected reply")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("lost lease left stream active")
	}
}
