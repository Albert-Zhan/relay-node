package egress

import (
	"context"
	"slices"
	"time"
)

const (
	healthyProbeInterval = 5 * time.Minute
	retryProbeInterval   = 30 * time.Second
	failedRoundThreshold = 3
	recoveryThreshold    = 2
)

// A round succeeds if either independent HTTPS target is reachable. Both
// targets share a ten-second budget; one target cannot consume the other's.
func (m *Manager) probeAutomatic(ctx context.Context, tag string, id uint64) Health {
	return probeTargets(ctx, func(ctx context.Context, url string) Health {
		return m.probeHTTP(ctx, tag, id, url)
	})
}

func probeTargets(parent context.Context, probe func(context.Context, string) Health) Health {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	var result Health
	for _, url := range [...]string{ProbeURL, "https://www.cloudflare.com/cdn-cgi/trace"} {
		if ctx.Err() != nil {
			break
		}
		request, stop := context.WithTimeout(ctx, 5*time.Second)
		result = probe(request, url)
		stop()
		if result.Ready {
			break
		}
	}
	return result
}

func (m *Manager) Check(ctx context.Context, key string) {
	m.check(ctx, key, time.Now(), m.probeAutomatic)
}

func (m *Manager) check(ctx context.Context, key string, now time.Time, probe func(context.Context, string, uint64) Health) {
	m.mu.Lock()
	m.collectRetired()
	b, ok := m.bindings[key]
	m.mu.Unlock()
	if !ok || ctx.Err() != nil {
		return
	}
	type candidate struct {
		tag string
		t   *target
		due time.Time
	}
	due := []candidate{}
	v := m.current.Load()
	for _, o := range b.config.Outbounds {
		tag := b.tags[o.ID]
		if t := v.targets[tag]; t != nil {
			t.healthMu.Lock()
			after := t.probeAfter
			t.healthMu.Unlock()
			if !now.Before(after) {
				due = append(due, candidate{tag, t, after})
			}
		}
	}
	// Frequent retries of a broken low-ID outbound must not starve other exits.
	slices.SortStableFunc(due, func(a, b candidate) int { return a.due.Compare(b.due) })
	for i, c := range due {
		if i >= 2 || ctx.Err() != nil {
			return
		}
		// One worker per node. Queue behind other waiting workers and
		// release after each exit so a busy node cannot skip its siblings.
		select {
		case m.probeSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		c.t.healthMu.Lock()
		if ctx.Err() != nil || now.Before(c.t.probeAfter) || m.current.Load().targets[c.tag] != c.t {
			c.t.healthMu.Unlock()
			<-m.probeSlots
			continue
		}
		c.t.probeAfter = now.Add(healthyProbeInterval)
		c.t.healthMu.Unlock()
		h := probe(ctx, c.tag, c.t.id)
		<-m.probeSlots
		if ctx.Err() != nil {
			return // Shutdown and license cancellation are not failed rounds.
		}
		c.t.recordHealth(h, now)
	}
}

func (t *target) recordHealth(h Health, now time.Time) {
	t.healthMu.Lock()
	defer t.healthMu.Unlock()
	previous := t.health.Load()
	if h.Ready {
		t.failures = 0
		if previous == nil || previous.Ready {
			t.successes = 0
			t.health.Store(&h)
			t.probeAfter = now.Add(healthyProbeInterval)
			return
		}
		t.successes++
		if t.successes >= recoveryThreshold {
			t.successes = 0
			t.health.Store(&h)
			t.probeAfter = now.Add(healthyProbeInterval)
			return
		}
	} else {
		t.successes = 0
		t.failures = min(failedRoundThreshold, t.failures+1)
		if previous != nil && !previous.Ready || t.failures >= failedRoundThreshold {
			t.health.Store(&h)
		}
	}
	t.probeAfter = now.Add(retryProbeInterval)
}
