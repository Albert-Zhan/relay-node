package poll

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestPollScheduleSpreadsNodesAndPreservesPeriod(t *testing.T) {
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	interval := time.Minute
	seconds := map[int]bool{}
	for id := 1; id <= 100; id++ {
		key := fmt.Sprintf("https://panel.test|%d|configuration", id)
		delay := pollDelay(now, interval, key)
		if delay <= 0 || delay > interval {
			t.Fatalf("node %d scheduled outside one interval: %v", id, delay)
		}
		seconds[int(delay/time.Second)] = true
		if got := pollDelay(now.Add(delay), interval, key); got != interval {
			t.Fatalf("phase drift: %v", got)
		}
		if got := pollDelay(now.Add(10*interval), interval, key); got != delay {
			t.Fatalf("missed periods changed phase: %v != %v", got, delay)
		}
	}
	if len(seconds) < 30 {
		t.Fatalf("100 nodes clustered in only %d seconds", len(seconds))
	}
	key := "https://panel.test|1"
	if pollDelay(now, interval, key+"|configuration") == pollDelay(now, interval, key+"|reports") {
		t.Fatal("network workers share the same phase")
	}
}

func TestPollScheduleCancellation(t *testing.T) {
	schedule := New(time.Hour, "node|reports")
	defer schedule.Stop()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if schedule.Wait(ctx) {
		t.Fatal("cancelled worker continued polling")
	}
}

func TestPushCoalescesWithoutStarvingFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(time.Minute, "panel|node")
		defer s.Stop()
		wake := make(chan struct{}, 1)
		// Arrange a tick 100ms after the first push.
		now := time.Now()
		time.Sleep(pollDelay(now, s.interval, s.key) + s.interval - 100*time.Millisecond)
		start := time.Now()
		wake <- struct{}{}
		if pushed, ok := s.Next(t.Context(), wake); !pushed || !ok || time.Since(start) > 100*time.Millisecond {
			t.Fatal("missed first wake")
		}
		// A change during the REST request must still get a second pass.
		wake <- struct{}{}
		go func() { time.Sleep(50 * time.Millisecond); wake <- struct{}{} }()
		if pushed, ok := s.Next(t.Context(), wake); !pushed || !ok || time.Since(start) < time.Second || time.Since(start) > 1100*time.Millisecond {
			t.Fatal("unbounded or dropped push", time.Since(start))
		}
		if len(wake) != 0 {
			t.Fatal("redundant hint left queued")
		}
		last := time.Now()
		if pushed, ok := s.Next(t.Context(), wake); pushed || !ok || time.Since(last) < 58*time.Second || time.Since(last) > time.Minute {
			t.Fatal("lost regular fallback", time.Since(last))
		}
	})
}
