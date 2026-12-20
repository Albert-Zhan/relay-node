package controller

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"time"
)

// pollSchedule gives each node and network worker a stable phase within its
// configured interval. Missed periods are skipped instead of replayed in a burst.
// It owns no goroutine and must be used by one worker.
type pollSchedule struct {
	timer    *time.Timer
	interval time.Duration
	key      string
}

func newPollSchedule(interval time.Duration, key string) *pollSchedule {
	return &pollSchedule{timer: time.NewTimer(interval), interval: interval, key: key}
}

func pollDelay(now time.Time, interval time.Duration, key string) time.Duration {
	sum := sha256.Sum256([]byte(key))
	phase := time.Duration(binary.LittleEndian.Uint64(sum[:8]) % uint64(interval))
	elapsed := time.Duration(now.UnixNano() % int64(interval))
	delay := phase - elapsed
	if delay <= 0 {
		delay += interval
	}
	return delay
}

func (s *pollSchedule) Wait(ctx context.Context) bool {
	return s.wait(ctx, nil)
}
func (s *pollSchedule) wait(ctx context.Context, wake <-chan struct{}) bool {
	s.timer.Reset(pollDelay(time.Now(), s.interval, s.key))
	select {
	case <-ctx.Done():
		return false
	case <-wake:
		return ctx.Err() == nil
	case <-s.timer.C:
		return ctx.Err() == nil
	}
}

func (s *pollSchedule) Stop() { s.timer.Stop() }
