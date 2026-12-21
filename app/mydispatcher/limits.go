package mydispatcher

import (
	"strings"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

type userScope struct{ panel, uid string }
type arrivals struct {
	since time.Time
	count int
}
type admissions struct {
	limits api.ConnectionLimits
	panels map[string]string
	nodes  map[string]int
	denied map[string]uint64
	users  map[userScope]int
	rates  map[userScope]arrivals
	sweep  time.Time
	udp    int
}

func (d *DefaultDispatcher) SetLimits(l api.ConnectionLimits) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.budget.limits.MaxUserRate != l.MaxUserRate {
		d.budget.rates = nil
	}
	if d.Limiter != nil && d.budget.limits.MaxBandwidthMbps != l.MaxBandwidthMbps {
		d.Limiter.SetMachineMbps(l.MaxBandwidthMbps)
	}
	d.budget.limits = l
}
func (d *DefaultDispatcher) SetNodeScope(tag, panel string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.budget.panels == nil {
		d.budget.panels = map[string]string{}
	}
	d.budget.panels[tag] = panel
}

// DrainLimitStats returns a bounded per-listener summary, without retaining
// user identities or logging an event for every rejected connection.
func (d *DefaultDispatcher) DrainLimitStats(tag string) (active int, refused uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	active, refused = d.budget.nodes[tag], d.budget.denied[tag]
	delete(d.budget.denied, tag)
	return
}

func (b *admissions) deny(tag string) bool {
	if b.denied == nil {
		b.denied = make(map[string]uint64)
	}
	b.denied[tag]++
	return false
}

func reached(n, limit int) bool { return limit > 0 && n >= limit }

// Caller holds the active-link mutex across admission and registration.
func (b *admissions) acquire(a *activeLink, total int, now time.Time) bool {
	l := b.limits
	key := userScope{b.panels[a.tag], a.user[strings.LastIndexByte(a.user, '|')+1:]}
	if reached(total, l.MaxConnections) || reached(b.nodes[a.tag], l.MaxNodeConnections) || reached(b.users[key], l.MaxUserConnections) || a.udp && reached(b.udp, l.MaxUDPSessions) {
		return b.deny(a.tag)
	}
	if l.MaxUserRate > 0 {
		if b.rates == nil {
			b.rates = map[userScope]arrivals{}
		}
		if !now.Before(b.sweep) {
			for k, v := range b.rates {
				if now.Sub(v.since) >= time.Second {
					delete(b.rates, k)
				}
			}
			b.sweep = now.Add(time.Second)
		}
		r := b.rates[key]
		if now.Sub(r.since) >= time.Second {
			r = arrivals{since: now}
		}
		if r.count >= l.MaxUserRate {
			return b.deny(a.tag)
		}
		r.count++
		b.rates[key] = r
	}
	if b.nodes == nil {
		b.nodes = map[string]int{}
		b.users = map[userScope]int{}
	}
	a.scope = key
	b.nodes[a.tag]++
	b.users[key]++
	if a.udp {
		b.udp++
	}
	return true
}
func (b *admissions) release(a *activeLink) {
	b.nodes[a.tag]--
	b.users[a.scope]--
	if b.nodes[a.tag] == 0 {
		delete(b.nodes, a.tag)
	}
	if b.users[a.scope] == 0 {
		delete(b.users, a.scope)
	}
	if a.udp {
		b.udp--
	}
}

func (d *DefaultDispatcher) ConnectionCounts() (active, udp int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.activeCount, d.budget.udp
}
