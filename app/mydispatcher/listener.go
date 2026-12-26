package mydispatcher

import (
	"fmt"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
)

// Listener describes bound sockets. UDP relayed inside TCP needs no UDP socket.
type Listener struct {
	Address  string
	Port     uint32
	TCP, UDP bool
}

func (l Listener) normalized() Listener {
	if filepath.IsAbs(l.Address) || strings.HasPrefix(l.Address, "@") {
		l.Address = filepath.Clean(l.Address)
		l.Port = 0
	} else if ip, err := netip.ParseAddr(strings.Trim(l.Address, "[]")); err == nil {
		ip = ip.Unmap()
		l.Address = ip.String()
		if ip.IsUnspecified() {
			l.Address = ""
		}
	}
	return l
}

func (l Listener) overlaps(other Listener) bool {
	if l.Port != other.Port || !(l.TCP && other.TCP || l.UDP && other.UDP) {
		return false
	}
	if l.Address == other.Address || l.Address == "" || other.Address == "" {
		return true
	}
	if l.Address == "localhost" || other.Address == "localhost" {
		addr := other.Address
		if addr == "localhost" {
			addr = l.Address
		}
		return addr == "127.0.0.1" || addr == "::1"
	}
	return false
}

// Keep the old and proposed sockets reserved during a rebuild. No network
// operation runs under this lock, and a failed claim leaves the old one intact.
func (d *DefaultDispatcher) ClaimListener(owner string, next Listener) error {
	return d.ClaimListeners(owner, next)
}

// Reserve the entire address set atomically. A failed IPv6 claim must
// not strand the proposed IPv4 socket or release the previous binding.
func (d *DefaultDispatcher) ClaimListeners(owner string, sockets ...Listener) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.listeners == nil {
		d.listeners = make(map[Listener]string)
	}
	for _, next := range sockets {
		next = next.normalized()
		for socket, current := range d.listeners {
			if owner != current && socket.overlaps(next) {
				addr := next.Address
				if addr == "" {
					addr = "*"
				}
				return fmt.Errorf("duplicate listener on %s port %d (already reserved by %s)", addr, next.Port, current)
			}
		}
	}
	for _, next := range sockets {
		d.listeners[next.normalized()] = owner
	}
	return nil
}

// KeepListener runs after either a successful switch or a complete rollback.
func (d *DefaultDispatcher) KeepListener(owner string, keep Listener) {
	d.KeepListeners(owner, keep)
}

func (d *DefaultDispatcher) KeepListeners(owner string, keep ...Listener) {
	for i := range keep {
		keep[i] = keep[i].normalized()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for socket, current := range d.listeners {
		if current == owner && !slices.Contains(keep, socket) {
			delete(d.listeners, socket)
		}
	}
}

// ForgetNode is called only after stopping the node's workers and handlers.
// Keep the admission fence for any late dispatch from an old connection.
func (d *DefaultDispatcher) ForgetNode(tag string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for socket, owner := range d.listeners {
		if owner == tag {
			delete(d.listeners, socket)
		}
	}
	delete(d.budget.panels, tag)
	delete(d.budget.denied, tag)
}
