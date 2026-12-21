package poll

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"time"
)

// Schedule gives each node and network worker a stable phase within its
// configured interval. Missed periods are skipped instead of replayed in a burst.
// It owns no goroutine and must be used by one worker.
type Schedule struct {
	timer    *time.Timer
	interval time.Duration
	key      string
	spread   time.Duration
	last     time.Time
}

func New(interval time.Duration, key string) *Schedule {
	sum := sha256.Sum256([]byte(key + "|push"))
	spread := time.Duration(binary.LittleEndian.Uint64(sum[:8]) % uint64(max(time.Nanosecond, min(500*time.Millisecond, interval/4))))
	return &Schedule{timer: time.NewTimer(interval), interval: interval, key: key, spread: spread}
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

func (s *Schedule) Wait(ctx context.Context) bool {
	_, ok := s.Next(ctx, nil)
	return ok
}

// Next merges hints into one REST pass, including a hint racing the regular
// timer. Only drain before the pass: a change during I/O must wake the next pass.
// The caller uses a one-slot channel; nil means periodic work only.
func (s *Schedule) Next(ctx context.Context, wake <-chan struct{}) (pushed, ok bool) {
	now := time.Now()
	due := now.Add(pollDelay(now, s.interval, s.key))
	earliest := s.last.Add(min(time.Second, s.interval/2))
	if wake != nil && due.Before(earliest) {
		// A push just covered this tick. Bound the fallback by one full interval.
		due = s.last.Add(s.interval)
	}
	s.timer.Reset(time.Until(due))
	select {
	case <-ctx.Done():
		return false, false
	case <-wake:
		pushed = true
		// Spread sibling configuration requests. A steady stream of hints
		// cannot postpone this deadline or run a tight loop.
		delay := max(time.Until(earliest), min(s.spread, time.Until(due)))
		if delay > 0 {
			s.timer.Reset(delay)
			select {
			case <-ctx.Done():
				return false, false
			case <-s.timer.C:
			}
		}
	case <-s.timer.C:
	}
	if wake != nil {
		select {
		case <-wake:
			pushed = true
		default:
		}
		s.last = time.Now()
	}
	return pushed, ctx.Err() == nil
}

func (s *Schedule) Stop() { s.timer.Stop() }
