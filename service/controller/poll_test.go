package controller

import (
	"context"
	"fmt"
	"testing"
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
	schedule := newPollSchedule(time.Hour, "node|reports")
	defer schedule.Stop()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if schedule.Wait(ctx) {
		t.Fatal("cancelled worker continued polling")
	}
}
