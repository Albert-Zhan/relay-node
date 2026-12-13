package panel

import (
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func eventually(t *testing.T, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("node state did not converge")
}

func TestRelayPanelDisableStopsConnectionsAndRecoversAfterReenable(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	state.disabled.Store(true)
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	eventually(t, func() bool {
		probe, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err != nil {
			return true
		}
		probe.Close()
		return false
	})
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("disabled node kept serving an old connection")
	} else if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
		t.Fatal("old connection was not closed")
	}
	// A temporary failure must never resurrect the suspended cached listener.
	state.broken.Store(true)
	state.disabled.Store(false)
	before := state.requests.Load()
	eventually(t, func() bool { return state.requests.Load() > before })
	if probe, err := net.DialTimeout("tcp", address, 100*time.Millisecond); err == nil {
		probe.Close()
		t.Fatal("network failure resurrected a disabled node")
	}
	state.broken.Store(false)
	eventually(t, func() bool {
		probe, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
		if err != nil {
			return false
		}
		probe.Close()
		return true
	})
}

func TestRelayPanelNetworkOutageRetainsRunningNode(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	state.broken.Store(true)
	before := state.requests.Load()
	eventually(t, func() bool { return state.requests.Load() > before })
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal("network failure removed the working node:", err)
	}
	conn.Close()
	state.broken.Store(false)
}

func TestResumeConflictDoesNotRemoveSiblingListener(t *testing.T) {
	firstPort, secondPort := availablePort(t), availablePort(t)
	for firstPort == secondPort {
		secondPort = availablePort(t)
	}
	first, state := panelAPI(t, firstPort)
	second, _ := panelAPI(t, secondPort)
	cfg := runtimeConfig(first.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	cfg.NodesConfig = append(cfg.NodesConfig, runtimeConfig(second.URL).NodesConfig[0])
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	target := echoServer(t).Addr().(*net.TCPAddr).Port
	conn, err := dialVLESS(t, secondPort, target)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	state.disabled.Store(true)
	eventually(t, func() bool {
		probe, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(firstPort)), time.Second)
		if err != nil {
			return true
		}
		probe.Close()
		return false
	})
	state.port.Store(int32(secondPort))
	before := state.userRequests.Load()
	state.disabled.Store(false)
	eventually(t, func() bool { return state.userRequests.Load() >= before+2 })
	conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(conn, "live"); err != nil {
		t.Fatal(err)
	}
	var buf [4]byte
	if _, err := io.ReadFull(conn, buf[:]); err != nil || string(buf[:]) != "live" {
		t.Fatal("conflicting resume broke sibling session", err)
	}
	probe, err := dialVLESS(t, secondPort, target)
	if err != nil {
		t.Fatal("conflicting resume removed sibling listener", err)
	}
	probe.Close()
	state.port.Store(int32(firstPort))
	waitListening(t, firstPort)
}

func TestPreflightRejectsDuplicateListenerBeforeActivation(t *testing.T) {
	port := availablePort(t)
	a, _ := panelAPI(t, port)
	b, _ := panelAPI(t, port)
	cfg := runtimeConfig(a.URL)
	cfg.NodesConfig = append(cfg.NodesConfig, runtimeConfig(b.URL).NodesConfig[0])
	t.Setenv("XRAY_LOCATION_ASSET", t.TempDir())
	if err := New(cfg).Preflight(); err == nil || !strings.Contains(err.Error(), "duplicate listener") {
		t.Fatalf("preflight missed duplicate listener: %v", err)
	}
}

func TestPreflightUsesEffectiveAddressAndNetwork(t *testing.T) {
	t.Setenv("XRAY_LOCATION_ASSET", t.TempDir())
	a, first := panelAPI(t, 13443)
	b, second := panelAPI(t, 13443)
	tunnel := func(ip string) map[string]any {
		return map[string]any{"relay_node": map[string]any{"version": 1, "listen_ip_version": 1, "listen_ip": ip}}
	}
	for _, tc := range []struct {
		ip              string
		vless, conflict bool
	}{
		{"10.201.0.2", true, false}, {"10.200.0.2", false, true}, {"10.200.0.2", true, true},
	} {
		first.overrides.Store(map[string]any{"extensions": tunnel("10.200.0.2")})
		second.overrides.Store(map[string]any{"extensions": tunnel(tc.ip), "enable_vless": tc.vless})
		cfg := runtimeConfig(a.URL)
		cfg.NodesConfig = append(cfg.NodesConfig, runtimeConfig(b.URL).NodesConfig[0])
		err := New(cfg).Preflight()
		if tc.conflict && (err == nil || !strings.Contains(err.Error(), "duplicate listener")) || !tc.conflict && err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}
