package panel

import "github.com/Albert-Zhan/relay-node/service/controller"

// A failed join has no controller. Keep the authoritative count separately
// so it cannot disappear from a deployment's readiness check.
type listenerSet struct {
	expected int
	nodes    []*controller.Controller
}

func (p *Panel) publishListeners(expected int) {
	// The supervisor replaces the controller slice on every reconciliation.
	p.listeners.Store(&listenerSet{expected: expected, nodes: p.controllers})
}

// ListenerCounts returns -1 for an unavailable identity. An authenticated
// empty assignment is a valid idle machine.
func (p *Panel) ListenerCounts() (ready, expected int) {
	state := p.listeners.Load()
	if state == nil {
		return 0, -1
	}
	for _, c := range state.nodes {
		if c.ListenerReady() {
			ready++
		}
	}
	return ready, state.expected
}
