package panel

import (
	"net"
	"strconv"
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

func TestSSPanelDisableStopsConnectionsAndRecoversAfterReenable(t *testing.T) {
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

func TestSSPanelNetworkOutageRetainsRunningNode(t *testing.T) {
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
