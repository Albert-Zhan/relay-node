package session

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing/common/logger"
)

type discardConn struct{ net.Conn }

func (discardConn) Write(p []byte) (int, error)      { return len(p), nil }
func (discardConn) SetWriteDeadline(time.Time) error { return nil }

func TestConcurrentStreamIOAndClose(t *testing.T) {
	for range 100 {
		session := NewServerSession(discardConn{}, nil, nil, logger.NOP())
		stream := newStream(1, session)
		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for range 100 {
				stream.Write([]byte("ping"))
			}
		}()
		go func() { defer wg.Done(); stream.Read(make([]byte, 1)) }()
		go func() { defer wg.Done(); stream.closeLocally() }()
		wg.Wait()
		if _, err := stream.Write([]byte("closed")); err == nil {
			t.Fatal("closed stream accepted a write")
		}
	}
}

func TestPoolHookInstalledConcurrentlyWithClose(t *testing.T) {
	for range 100 {
		session := NewServerSession(discardConn{}, nil, nil, logger.NOP())
		stream := newStream(1, session)
		var calls atomic.Int32
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); stream.setDieHook(func() { calls.Add(1) }) }()
		go func() { defer wg.Done(); stream.closeWithError(io.ErrClosedPipe) }()
		wg.Wait()
		if calls.Load() != 1 {
			t.Fatalf("close hook called %d times", calls.Load())
		}
	}
}
