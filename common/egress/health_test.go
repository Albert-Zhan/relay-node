package egress

import (
	"context"
	"testing"
	"time"
)

func TestAutomaticHealthRequiresConsecutiveFailuresAndRecovery(t *testing.T) {
	m := testManager(t)
	cfg := testRoutingConfig()
	if err := m.Apply(t.Context(), "node", "in", cfg, false); err != nil {
		t.Fatal(err)
	}
	tag := pick(t, m, "in", "example.com")
	now := time.Now().Add(time.Minute)
	steps := []struct {
		ready, allowed bool
		delay          time.Duration
	}{
		{true, true, healthyProbeInterval},
		{false, true, retryProbeInterval},
		{false, true, retryProbeInterval},
		{true, true, healthyProbeInterval}, // A success resets the failure streak.
		{false, true, retryProbeInterval},
		{false, true, retryProbeInterval},
		{false, false, retryProbeInterval},
		{true, false, retryProbeInterval},  // One success does not reopen the exit.
		{false, false, retryProbeInterval}, // A failure resets recovery progress.
		{true, false, retryProbeInterval},
		{true, true, healthyProbeInterval},
	}
	for i, step := range steps {
		calls := 0
		m.check(t.Context(), "node", now, func(_ context.Context, selected string, id uint64) Health {
			calls++
			if selected != tag || id != 1 {
				t.Fatal("probe crossed node/outbound scope")
			}
			h := Health{OutboundID: id, CheckedAt: time.Now().Unix(), Ready: step.ready, HTTPStatus: 204}
			if !step.ready {
				h.HTTPStatus, h.Error = 0, "probe_failed"
			}
			return h
		})
		if calls != 1 {
			t.Fatalf("step %d: probe count %d", i, calls)
		}
		if selected, ok := m.Resolve(tag, false); ok != step.allowed || ok && selected != tag {
			t.Fatalf("step %d: transient result changed policy: %q %v", i, selected, ok)
		}
		// A call before the next deadline must not issue another request.
		m.check(t.Context(), "node", now.Add(step.delay-time.Nanosecond), func(context.Context, string, uint64) Health {
			t.Fatal("probe ignored its retry/cache deadline")
			return Health{}
		})
		now = now.Add(step.delay)
	}
}

func TestAutomaticHealthUnknownAndCancelledRounds(t *testing.T) {
	m := testManager(t)
	if err := m.Apply(t.Context(), "node", "in", testRoutingConfig(), false); err != nil {
		t.Fatal(err)
	}
	tag := pick(t, m, "in", "example.com")
	now := time.Now().Add(time.Minute)
	for i := range 3 {
		m.check(t.Context(), "node", now, func(context.Context, string, uint64) Health {
			return Health{OutboundID: 1, CheckedAt: time.Now().Unix(), Error: "probe_timeout"}
		})
		_, allowed := m.Resolve(tag, false)
		if allowed != (i < 2) || (len(m.Health("node")) == 0) != (i < 2) {
			t.Fatal("unconfirmed startup failures were treated as a measured outage", i)
		}
		now = now.Add(retryProbeInterval)
	}
	ctx, cancel := context.WithCancel(t.Context())
	m.check(ctx, "node", now, func(context.Context, string, uint64) Health {
		cancel()
		return Health{OutboundID: 1, CheckedAt: time.Now().Unix(), Ready: true, HTTPStatus: 204}
	})
	if _, ok := m.Resolve(tag, false); ok {
		t.Fatal("cancelled round changed confirmed health")
	}
}

func TestAutomaticProbeUsesIndependentTargetsAndBoundedBudget(t *testing.T) {
	for _, first := range []bool{false, true} {
		calls := 0
		urls := map[string]bool{}
		result := probeTargets(t.Context(), func(ctx context.Context, url string) Health {
			calls++
			urls[url] = true
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) > 5*time.Second {
				t.Fatal("one target can consume the full round budget")
			}
			ready := first || calls == 2
			return Health{Ready: ready}
		})
		if !result.Ready || first && calls != 1 || !first && (calls != 2 || len(urls) != 2) {
			t.Fatal("one failed target incorrectly marked the exit down", first, calls)
		}
	}
}

func TestAutomaticHealthRetriesDoNotStarveOtherOutbounds(t *testing.T) {
	m := testManager(t)
	cfg := testRoutingConfig()
	cfg.Outbounds = append(cfg.Outbounds, Outbound{ID: 2, Protocol: "socks", Address: "127.0.0.1", Port: 1081}, Outbound{ID: 3, Protocol: "socks", Address: "127.0.0.1", Port: 1082})
	if err := m.Apply(t.Context(), "node", "in", cfg, false); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Minute)
	seen := map[uint64]int{}
	probe := func(_ context.Context, _ string, id uint64) Health {
		seen[id]++
		return Health{OutboundID: id, CheckedAt: time.Now().Unix(), Error: "probe_failed"}
	}
	m.check(t.Context(), "node", now, probe)
	if len(seen) != 2 {
		t.Fatal("automatic round exceeded its work limit", seen)
	}
	m.check(t.Context(), "node", now.Add(retryProbeInterval), probe)
	if seen[3] != 1 {
		t.Fatal("fast retries starved an unchecked exit", seen)
	}
	m.probeSlots <- struct{}{}
	defer func() { <-m.probeSlots }()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	m.check(ctx, "node", now.Add(time.Minute), func(context.Context, string, uint64) Health {
		t.Fatal("automatic check bypassed the process-wide probe limit")
		return Health{}
	})
}

func TestBusyProbeWaitsForSlot(t *testing.T) {
	m := testManager(t)
	if err := m.Apply(t.Context(), "node", "in", testRoutingConfig(), false); err != nil {
		t.Fatal(err)
	}
	m.probeSlots <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan bool, 1)
	go func() {
		ran := false
		m.check(ctx, "node", time.Now().Add(time.Minute), func(context.Context, string, uint64) Health { ran = true; return Health{Ready: true} })
		done <- ran
	}()
	select {
	case <-done:
		t.Fatal("busy slot dropped the check")
	case <-time.After(25 * time.Millisecond):
	}
	<-m.probeSlots
	if !<-done {
		t.Fatal("waiting node did not probe")
	}
}
