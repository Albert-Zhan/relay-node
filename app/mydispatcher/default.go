package mydispatcher

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/xtls/xray-core/app/proxyman"
	coreoutbound "github.com/xtls/xray-core/app/proxyman/outbound"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/transport"

	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/Albert-Zhan/relay-node/common/rule"
)

// DefaultDispatcher decorates outbound management with RelayNode's user policies.
// The official routing dispatcher remains registered for VLESS and Mux, which
// require its concrete type. Every outbound, including custom routes, passes
// through this manager.
type DefaultDispatcher struct {
	lifetime context.Context
	budget   admissions
	Egress   *egress.Manager
	outbound.Manager
	Limiter     *limiter.Limiter
	RuleManager *rule.Manager
	mu          sync.Mutex
	active      map[string]map[string]map[*activeLink]struct{}
	activeCount int
	blocked     map[string]bool
	admitted    map[string]map[string]bool
	listeners   map[Listener]string
}

func init() {
	common.Must(common.RegisterConfig((*Config)(nil), func(ctx context.Context, _ interface{}) (interface{}, error) {
		manager, err := coreoutbound.New(ctx, &proxyman.OutboundConfig{})
		if err != nil {
			return nil, err
		}
		return &DefaultDispatcher{lifetime: ctx,
			Manager:     manager,
			Limiter:     limiter.New(),
			RuleManager: rule.New(),
			blocked:     make(map[string]bool),
		}, nil
	}))
}

func (*DefaultDispatcher) Type() interface{} { return Type() }

func (d *DefaultDispatcher) Close() error {
	return errors.Join(d.CloseInbound(""), d.Manager.Close(), d.Limiter.Close())
}

type activeLink struct {
	scope  userScope
	udp    bool
	tag    string
	user   string
	reader buf.Reader
	writer buf.Writer
	cancel context.CancelFunc
	done   chan struct{}
}

func (d *DefaultDispatcher) OpenInbound(tag string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.blocked, tag)
}

// CloseInbound cancels active policy links and waits before counters are drained.
func (d *DefaultDispatcher) CloseInbound(tag string) error {
	d.mu.Lock()
	if d.blocked == nil {
		d.blocked = make(map[string]bool)
	}
	d.blocked[tag] = true
	// Keep the admission fence for late requests, without retaining every
	// credential from a retired port. SetUserAccess repopulates it on reopen.
	if _, managed := d.admitted[tag]; managed {
		d.admitted[tag] = nil
	}
	var links []*activeLink
	if tag == "" {
		for _, users := range d.active {
			for _, group := range users {
				for link := range group {
					links = append(links, link)
				}
			}
		}
	} else {
		for _, group := range d.active[tag] {
			for link := range group {
				links = append(links, link)
			}
		}
	}
	d.mu.Unlock()
	return closeLinks(links)
}

// SetUserAccess atomically fences stale authenticated requests and snapshots
// links to cancel. Credential generations live in the user key, scoped by tag.
// Newly authorized links are never included in this cancellation snapshot.
func (d *DefaultDispatcher) SetUserAccess(tag string, users []string) error {
	next := make(map[string]bool, len(users))
	for _, user := range users {
		next[user] = true
	}
	d.mu.Lock()
	if d.admitted == nil {
		d.admitted = make(map[string]map[string]bool)
	}
	d.admitted[tag] = next
	var links []*activeLink
	for user, group := range d.active[tag] {
		if !next[user] {
			for link := range group {
				links = append(links, link)
			}
		}
	}
	d.mu.Unlock()
	return closeLinks(links)
}

// Caller holds mu. An unregistered inbound is left to its original policy.
func (d *DefaultDispatcher) userAdmitted(tag, user string) bool {
	users, managed := d.admitted[tag]
	return !managed || users[user]
}
func closeLinks(links []*activeLink) error {
	for _, link := range links {
		link.cancel()
		common.Interrupt(link.reader)
		common.Interrupt(link.writer)
	}
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for _, link := range links {
		select {
		case <-link.done:
		case <-timeout.C:
			return fmt.Errorf("timed out stopping connections")
		}
	}
	return nil
}

func (d *DefaultDispatcher) GetHandler(tag string) outbound.Handler {
	return d.wrap(d.Manager.GetHandler(tag), false)
}

func (d *DefaultDispatcher) GetDefaultHandler() outbound.Handler {
	handler := d.Manager.GetDefaultHandler()
	if handler == nil {
		handler = unavailableDefaultHandler{}
	}
	return d.wrap(handler, true)
}

// Removing the core's first handler clears its default pointer. A live node
// still has its own default outbound and must remain usable.
type unavailableDefaultHandler struct{}

func (unavailableDefaultHandler) Start() error                         { return nil }
func (unavailableDefaultHandler) Close() error                         { return nil }
func (unavailableDefaultHandler) Tag() string                          { return "" }
func (unavailableDefaultHandler) SenderSettings() *serial.TypedMessage { return nil }
func (unavailableDefaultHandler) ProxySettings() *serial.TypedMessage  { return nil }
func (unavailableDefaultHandler) Dispatch(ctx context.Context, link *transport.Link) {
	reject(ctx, link, fmt.Errorf("default outbound is unavailable"))
}

func (d *DefaultDispatcher) ListHandlers(ctx context.Context) []outbound.Handler {
	handlers := d.Manager.ListHandlers(ctx)
	for i, h := range handlers {
		handlers[i] = d.wrap(h, false)
	}
	return handlers
}

func (d *DefaultDispatcher) Select(selectors []string) []string {
	if selector, ok := d.Manager.(outbound.HandlerSelector); ok {
		return selector.Select(selectors)
	}
	return nil
}

func (d *DefaultDispatcher) wrap(h outbound.Handler, fallback bool) outbound.Handler {
	if h == nil {
		return nil
	}
	return &policyHandler{Handler: h, owner: d, fallback: fallback}
}

type policyContextKey struct{}

type policyHandler struct {
	outbound.Handler
	owner    *DefaultDispatcher
	fallback bool
}

func (d *DefaultDispatcher) managedInbound(tag string) bool {
	d.mu.Lock()
	_, managed := d.admitted[tag]
	d.mu.Unlock()
	return managed || d.Limiter.HasInbound(tag)
}

func (h *policyHandler) Dispatch(ctx context.Context, link *transport.Link) {
	// Apply the process lifetime even to custom inbounds and untracked routes.
	if lifetime := h.owner.lifetime; lifetime != nil && lifetime.Done() != nil {
		request, cancel := context.WithCancel(ctx)
		defer cancel()
		reader, writer := link.Reader, link.Writer
		stop := context.AfterFunc(lifetime, func() {
			cancel()
			common.Interrupt(reader)
			common.Interrupt(writer)
		})
		defer stop()
		if err := lifetime.Err(); err != nil {
			reject(ctx, link, err)
			return
		}
		ctx = request
	}
	in := session.InboundFromContext(ctx)
	handler := h.Handler
	if h.fallback && in != nil {
		// Preserve each node's SendIP when no explicit route selected an outbound.
		if nodeHandler := h.owner.Manager.GetHandler(in.Tag); nodeHandler != nil {
			handler = nodeHandler
		}
	}
	if ctx.Value(policyContextKey{}) != nil || in == nil || in.User == nil || in.User.Email == "" || !h.owner.managedInbound(in.Tag) {
		handler.Dispatch(ctx, link)
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	active := &activeLink{tag: in.Tag, user: in.User.Email, reader: link.Reader, writer: link.Writer, cancel: cancel, done: make(chan struct{})}
	outbounds := session.OutboundsFromContext(ctx)
	if len(outbounds) > 0 {
		active.udp = outbounds[len(outbounds)-1].Target.Network.String() == "udp"
	}
	h.owner.mu.Lock()
	if h.owner.blocked[""] || h.owner.blocked[in.Tag] || !h.owner.userAdmitted(in.Tag, in.User.Email) {
		h.owner.mu.Unlock()
		cancel()
		reject(ctx, link, fmt.Errorf("node or user is no longer admitted"))
		return
	}
	if !h.owner.budget.acquire(active, h.owner.activeCount, time.Now()) {
		h.owner.mu.Unlock()
		cancel()
		reject(ctx, link, fmt.Errorf("connection limit reached"))
		return
	}
	h.owner.track(active)
	h.owner.mu.Unlock()
	defer func() {
		cancel()
		h.owner.mu.Lock()
		h.owner.untrack(active)
		h.owner.budget.release(active)
		h.owner.mu.Unlock()
		close(active.done)
	}()

	if len(outbounds) > 0 {
		ob := outbounds[len(outbounds)-1]
		original := ob.Target
		if ob.OriginalTarget.IsValid() {
			original = ob.OriginalTarget
		}
		dest := ob.Target
		if ob.RouteTarget.IsValid() {
			dest = ob.RouteTarget
		}
		protocol := ""
		if content := session.ContentFromContext(ctx); content != nil {
			protocol = content.Protocol
		}
		if h.owner.RuleManager.DetectConnection(in.Tag, dest.String(), original.String(), in.User.Email, protocol) {
			reject(ctx, link, fmt.Errorf("destination rejected by node rule"))
			return
		}
	}
	if h.owner.Egress != nil && len(outbounds) > 0 {
		ob := outbounds[len(outbounds)-1]
		if !h.owner.Egress.Guard(in.Tag, ob.Target, ob.OriginalTarget) {
			reject(ctx, link, fmt.Errorf("private destination rejected"))
			return
		}
		selected, ok := h.owner.Egress.Resolve(handler.Tag(), ob.Target.Network.String() == "udp")
		if !ok {
			reject(ctx, link, fmt.Errorf("selected outbound is unavailable or does not support UDP"))
			return
		}
		if selected != handler.Tag() {
			handler = h.owner.Manager.GetHandler(selected)
			if handler == nil {
				reject(ctx, link, fmt.Errorf("fallback outbound missing"))
				return
			}
		}
		release := h.owner.Egress.Acquire(handler.Tag())
		defer release()
	}
	ip := ""
	if in.Source.Address != nil {
		ip = in.Source.Address.String()
	}
	buckets, release, err := h.owner.Limiter.AcquireWithCancel(ctx, in.Tag, in.User.Email, ip, func() {
		cancel()
		common.Interrupt(active.reader)
		common.Interrupt(active.writer)
	})
	if err != nil {
		reject(ctx, link, err)
		return
	}
	defer release()
	// Vision's zero-copy path would bypass policy readers and writers.
	if in.CanSpliceCopy != 3 {
		in.CanSpliceCopy = 3
	}
	ctx = context.WithValue(ctx, policyContextKey{}, true)
	if len(buckets) > 0 {
		link.Reader = limiter.NewReader(ctx, link.Reader, buckets...)
		link.Writer = limiter.NewWriter(ctx, link.Writer, buckets...)
	}
	// Statistics are owned by the official dispatcher; do not count bytes twice.
	handler.Dispatch(ctx, link)
}

func reject(ctx context.Context, link *transport.Link, err error) {
	session.SubmitOutboundErrorToOriginator(ctx, err)
	common.Close(link.Writer)
	common.Interrupt(link.Reader)
}

// The admission check, indexes and process count share the same mutex.
func (d *DefaultDispatcher) track(a *activeLink) {
	if d.active == nil {
		d.active = make(map[string]map[string]map[*activeLink]struct{})
	}
	users := d.active[a.tag]
	if users == nil {
		users = make(map[string]map[*activeLink]struct{})
		d.active[a.tag] = users
	}
	if users[a.user] == nil {
		users[a.user] = make(map[*activeLink]struct{})
	}
	users[a.user][a] = struct{}{}
	d.activeCount++
}
func (d *DefaultDispatcher) untrack(a *activeLink) {
	users := d.active[a.tag]
	group := users[a.user]
	delete(group, a)
	d.activeCount--
	if len(group) == 0 {
		delete(users, a.user)
	}
	if len(users) == 0 {
		delete(d.active, a.tag)
	}
}
