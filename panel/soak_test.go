package panel

import (
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

// Opt in to an extended test with real loopback VLESS streams, concurrent
// reports and repeated denial/recovery of one sibling.
func TestMachineSoak(t *testing.T) {
	raw := os.Getenv("RELAY_NODE_SOAK")
	if raw == "" {
		t.Skip("set RELAY_NODE_SOAK to an explicit duration")
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration < 10*time.Second {
		t.Fatal("use at least 10s")
	}
	const count = 8
	var servers []*httptest.Server
	var state *mockState
	var ports []int
	for len(ports) < count {
		port := availablePort(t)
		used := false
		for _, p := range ports {
			if p == port {
				used = true
			}
		}
		if used {
			continue
		}
		server, s := panelAPI(t, port)
		if state == nil {
			state = s
		}
		ports = append(ports, port)
		servers = append(servers, server)
	}
	target := echoServer(t).Addr().(*net.TCPAddr).Port
	cfg := fixtureConfig(t, servers...)
	cfg.Machine.ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if err = p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	wait := func(n int) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if actual, total := p.ListenerCounts(); actual == n && total == count {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("expected %d/%d ready", n, count)
	}
	wait(count)
	var streams []net.Conn
	for _, port := range ports[1:] {
		for range 8 {
			conn, e := dialVLESS(t, port, target)
			if e != nil {
				t.Fatal(e)
			}
			streams = append(streams, conn)
			defer conn.Close()
		}
	}
	start := time.Now()
	rounds := 0
	for time.Since(start) < duration {
		state.disabled.Store(true)
		wait(count - 1)
		var wg sync.WaitGroup
		for _, conn := range streams {
			wg.Go(func() {
				conn.SetDeadline(time.Now().Add(3 * time.Second))
				buf := make([]byte, 4)
				if _, err := conn.Write([]byte("ping")); err != nil {
					t.Error(err)
					return
				}
				if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
					t.Error("healthy stream interrupted", err)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			return
		}
		state.disabled.Store(false)
		wait(count)
		conn, e := dialVLESS(t, ports[0], target)
		if e != nil {
			t.Fatal(e)
		}
		conn.Close()
		rounds++
		if rounds%30 == 0 {
			t.Logf("completed %d cycles", rounds)
		}
	}
	t.Log(fmt.Sprintf("%d streams, %d fault/recovery cycles in %s", len(streams), rounds, time.Since(start)))
}
