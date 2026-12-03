package mydispatcher

import (
	"context"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/transport"
)

type noDefaultManager struct {
	outbound.Manager
	node outbound.Handler
}

func (*noDefaultManager) GetDefaultHandler() outbound.Handler { return nil }
func (m *noDefaultManager) GetHandler(tag string) outbound.Handler {
	if tag == "live-node" {
		return m.node
	}
	return nil
}

func TestNodeDefaultSurvivesRemovalOfCoreDefault(t *testing.T) {
	entered := make(chan string, 1)
	d := &DefaultDispatcher{Manager: &noDefaultManager{node: &waitingHandler{entered: entered}}, Limiter: limiter.New()}
	defer d.Limiter.Close()
	h := d.GetDefaultHandler()
	if h == nil {
		t.Fatal("live node lost its fallback after the core default was removed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx = session.ContextWithInbound(ctx, &session.Inbound{Tag: "live-node", User: &protocol.MemoryUser{Email: "test-user"}})
	done := make(chan struct{})
	go func() { defer close(done); h.Dispatch(ctx, &transport.Link{}) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("live node's own default was not selected")
	}
	cancel()
	<-done
}
