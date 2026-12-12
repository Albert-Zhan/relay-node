package panel

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/xtls/xray-core/features/outbound"
)

type failingRemoval struct {
	outbound.Manager
	calls     atomic.Int32
	fail      atomic.Bool
	once      atomic.Bool
	state     *mockState
	skipFirst bool
}

func (m *failingRemoval) RemoveHandler(ctx context.Context, tag string) error {
	call := m.calls.Add(1)
	if (!m.skipFirst || call > 1) && (m.fail.Load() || m.once.CompareAndSwap(true, false)) {
		m.state.broken.Store(true) // Recovery must use cached state.
		return errors.New("injected outbound removal failure")
	}
	return m.Manager.RemoveHandler(ctx, tag)
}

func TestFailedInstallCleanupIsRetriedBeforeCachedRecovery(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if err := p.Prepare(); err != nil {
		t.Fatal(err)
	}
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	next := occupied.Addr().(*net.TCPAddr).Port
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	tag := p.controllers[0].Tag
	failure := &failingRemoval{Manager: manager.Manager, state: state, skipFirst: true}
	failure.fail.Store(true)
	manager.Manager = failure
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { failure.fail.Store(false); p.Close() })
	state.port.Store(int32(next))
	deadline := time.Now().Add(4 * time.Second)
	for !state.broken.Load() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !state.broken.Load() {
		t.Fatal("install rollback did not reach injected failure")
	}
	// Make the panel unavailable while allowing cleanup of the failed candidate.
	failure.fail.Store(false)
	waitListening(t, port)
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatalf("cached listener was not restored: %v", err)
	}
	conn.Close()
	if manager.Manager.GetHandler(tag) == nil || p.controllers[0].Tag != tag {
		t.Fatal("rollback failed to restore stable outbound")
	}
}

func waitListening(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 50*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("port %d did not recover", port)
}

func TestNodeRemovalFailureRecoversWithoutPanel(t *testing.T) {
	for _, persistent := range []bool{false, true} {
		name := "single_failure"
		if persistent {
			name = "persistent_failure_then_recovery"
		}
		t.Run(name, func(t *testing.T) {
			echo := echoServer(t)
			port, next := availablePort(t), availablePort(t)
			for port == next {
				next = availablePort(t)
			}
			server, state := panelAPI(t, port)
			cfg := runtimeConfig(server.URL)
			cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
			p := New(cfg)
			if err := p.Prepare(); err != nil {
				t.Fatal(err)
			}
			manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
			failure := &failingRemoval{Manager: manager.Manager, state: state}
			manager.Manager = failure
			if err := p.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { failure.fail.Store(false); p.Close() })
			failure.fail.Store(persistent)
			failure.once.Store(!persistent)
			state.port.Store(int32(next))
			deadline := time.Now().Add(4 * time.Second)
			for !state.broken.Load() && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if !state.broken.Load() {
				t.Fatal("update did not reach injected failure")
			}
			if persistent {
				// Both initial teardown and immediate rollback must fail before
				// allowing the next poll to repair the cached listener.
				for failure.calls.Load() < 2 && time.Now().Before(deadline) {
					time.Sleep(20 * time.Millisecond)
				}
				if failure.calls.Load() < 2 {
					t.Fatal("rollback did not run")
				}
				failure.fail.Store(false)
			}
			waitListening(t, port)
			conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
			if err != nil {
				t.Fatalf("cached node did not forward traffic: %v", err)
			}
			conn.Close()
		})
	}
}

func TestNodePortConflictRestoresAndRetries(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { occupied.Close() })
	next := occupied.Addr().(*net.TCPAddr).Port
	before := state.userRequests.Load()
	state.port.Store(int32(next))
	deadline := time.Now().Add(4 * time.Second)
	for state.userRequests.Load() < before+2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if state.userRequests.Load() < before+2 {
		t.Fatal("node update was not retried")
	}
	// A fetch counter marks the start of a poll, before listener rollback has
	// finished. Wait for actual forwarding instead of racing that transition.
	eventually(t, func() bool {
		conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	})
	occupied.Close()
	waitListening(t, next)
	conn, err := dialVLESS(t, next, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatalf("desired node did not recover: %v", err)
	}
	conn.Close()
}
