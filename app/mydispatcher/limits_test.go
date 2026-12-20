package mydispatcher

import (
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestLimitsAcrossNodesAndCredentialGenerations(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name   string
		limit  api.ConnectionLimits
		second activeLink
		want   bool
	}{
		{"process", api.ConnectionLimits{MaxConnections: 1}, activeLink{tag: "b", user: "b|key|2"}, false},
		{"node", api.ConnectionLimits{MaxNodeConnections: 1}, activeLink{tag: "a", user: "a|key|2"}, false},
		{"sibling", api.ConnectionLimits{MaxNodeConnections: 1}, activeLink{tag: "b", user: "b|key|2"}, true},
		{"user", api.ConnectionLimits{MaxUserConnections: 1}, activeLink{tag: "b", user: "b|new|1"}, false},
		{"other panel", api.ConnectionLimits{MaxUserConnections: 1}, activeLink{tag: "c", user: "c|key|1"}, true},
		{"udp", api.ConnectionLimits{MaxUDPSessions: 1}, activeLink{tag: "b", user: "b|key|2", udp: true}, false},
		{"tcp", api.ConnectionLimits{MaxUDPSessions: 1}, activeLink{tag: "a", user: "a|key|1"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := admissions{limits: tc.limit, panels: map[string]string{"a": "one", "b": "one", "c": "two"}}
			a := &activeLink{tag: "a", user: "a|old|1", udp: true}
			if !b.acquire(a, 0, now) {
				t.Fatal("first rejected")
			}
			if ok := b.acquire(&tc.second, 1, now); ok != tc.want {
				t.Fatalf("accepted=%v", ok)
			} else if ok {
				b.release(&tc.second)
			}
			b.release(a)
			if len(b.users)+len(b.nodes)+b.udp != 0 || !b.acquire(a, 0, now) {
				t.Fatal("slot leaked")
			}
		})
	}
}
func TestNewConnectionsRateSurvivesClose(t *testing.T) {
	now := time.Now()
	b := admissions{limits: api.ConnectionLimits{MaxUserRate: 1}}
	a := &activeLink{tag: "a", user: "a|old|1"}
	if !b.acquire(a, 0, now) {
		t.Fatal("first rejected")
	}
	b.release(a)
	if b.acquire(a, 0, now.Add(time.Millisecond)) || !b.acquire(a, 0, now.Add(time.Second)) {
		t.Fatal("rate window")
	}
}
