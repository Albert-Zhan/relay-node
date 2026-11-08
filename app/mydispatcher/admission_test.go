package mydispatcher

import (
	"context"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/Albert-Zhan/relay-node/common/rule"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/transport"
)

type waitingHandler struct {
	outbound.Handler
	entered chan string
}

func (h *waitingHandler) Dispatch(ctx context.Context, _ *transport.Link) {
	h.entered <- session.InboundFromContext(ctx).User.Email
	<-ctx.Done()
}

func TestCredentialFenceClosesOldLinksAndRejectsStaleAuthentication(t *testing.T) {
	d := &DefaultDispatcher{Limiter: limiter.New(), RuleManager: rule.New()}
	defer d.Limiter.Close()
	old := api.UserInfo{UID: 1, UUID: "old"}
	fresh := old
	fresh.UUID = "fresh"
	oldKey, newKey := api.UserTag("a", old), api.UserTag("a", fresh)
	otherKey := api.UserTag("b", old)
	all := []api.UserInfo{old, fresh}
	for _, tag := range []string{"a", "b"} {
		if err := d.Limiter.AddInboundLimiter(tag, 0, &all, nil); err != nil {
			t.Fatal(err)
		}
	}
	d.SetUserAccess("a", []string{oldKey})
	d.SetUserAccess("b", []string{otherKey})
	entered := make(chan string, 8)
	h := &policyHandler{owner: d, Handler: &waitingHandler{entered: entered}}
	dispatch := func(tag, key string) chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			ctx := session.ContextWithInbound(context.Background(), &session.Inbound{Tag: tag, User: &protocol.MemoryUser{Email: key}})
			h.Dispatch(ctx, &transport.Link{Reader: buf.NewReader(nil), Writer: buf.Discard})
		}()
		return done
	}
	oldDone := dispatch("a", oldKey)
	otherDone := dispatch("b", otherKey)
	for range 2 {
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("allowed link not dispatched")
		}
	}
	if err := d.SetUserAccess("a", []string{newKey}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-oldDone:
	case <-time.After(time.Second):
		t.Fatal("revoked link not stopped")
	}
	select {
	case <-otherDone:
		t.Fatal("another node's user was disconnected")
	default:
	}
	// Simulates an inbound authenticated before rotation, reaching dispatch late.
	staleDone := dispatch("a", oldKey)
	select {
	case <-staleDone:
	case <-time.After(time.Second):
		t.Fatal("stale credential passed admission fence")
	}
	select {
	case key := <-entered:
		t.Fatal("stale request reached outbound", key)
	default:
	}
	freshDone := dispatch("a", newKey)
	select {
	case key := <-entered:
		if key != newKey {
			t.Fatal(key)
		}
	case <-time.After(time.Second):
		t.Fatal("new credentials rejected")
	}
	d.SetUserAccess("a", []string{newKey})
	select {
	case <-freshDone:
		t.Fatal("fresh connection cancelled by repeated sync")
	default:
	}
	d.SetUserAccess("a", nil)
	d.Limiter.DeleteInboundLimiter("a")
	lateDone := dispatch("a", newKey)
	select {
	case <-lateDone:
	case <-time.After(time.Second):
		t.Fatal("removed limiter bypassed the credential fence")
	}
	select {
	case <-entered:
		t.Fatal("stale authenticated request bypassed managed policy")
	default:
	}
	d.SetUserAccess("b", nil)
	<-freshDone
	<-otherDone
}
