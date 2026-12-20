//go:build with_anytls

package anytls

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	anytls "github.com/anytls/sing-anytls"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/pipe"
)

type testPolicy struct{ policy.Manager }

func (testPolicy) ForLevel(uint32) policy.Session {
	return policy.Session{Timeouts: policy.Timeout{Handshake: time.Second, ConnectionIdle: time.Second}}
}

type echoDispatcher struct{ routing.Dispatcher }

func (echoDispatcher) Dispatch(context.Context, xnet.Destination) (*transport.Link, error) {
	r, w := pipe.New()
	return &transport.Link{Reader: r, Writer: w}, nil
}

type fragmentedConn struct{ net.Conn }

func (c fragmentedConn) Write(b []byte) (int, error) {
	for i := range b {
		if _, err := c.Conn.Write(b[i : i+1]); err != nil {
			return i, err
		}
	}
	return len(b), nil
}

func TestFragmentedAuthenticationAndCredentialRevocation(t *testing.T) {
	s := &Server{users: map[string]*protocol.MemoryUser{}, passwords: map[[32]byte]*protocol.MemoryUser{}, connections: map[*connection]bool{}, policy: testPolicy{}}
	user := &protocol.MemoryUser{Email: "node|user|1", Account: &MemoryAccount{Password: "test-password"}}
	if err := s.AddUser(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	if err := s.AddUser(t.Context(), &protocol.MemoryUser{Email: "node|other|2", Account: &MemoryAccount{Password: "test-password"}}); err == nil {
		t.Fatal("duplicate password accepted")
	}
	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ctx := session.ContextWithInbound(t.Context(), &session.Inbound{Tag: "node"})
		s.Process(ctx, xnet.Network_TCP, serverConn, echoDispatcher{})
	}()
	client, err := anytls.NewClient(t.Context(), anytls.ClientConfig{Password: "test-password", Logger: logger.NOP(), DialOut: func(context.Context) (net.Conn, error) { return fragmentedConn{clientConn}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close(); s.Close(); <-done })
	conn, err := client.CreateProxy(t.Context(), M.ParseSocksaddr("127.0.0.1:80"))
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 4)
	if _, err := io.ReadFull(conn, buffer); err != nil || string(buffer) != "ping" {
		t.Fatalf("fragmented authentication: %q %v", buffer, err)
	}
	s.mu.Lock()
	original := s.active[user]
	s.mu.Unlock()
	other := &protocol.MemoryUser{Email: "node|other|2", Account: &MemoryAccount{Password: "other-password"}}
	if err := s.AddUser(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveUser(t.Context(), other.Email); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	retained := original != nil && s.active[user] == original && len(s.active) == 1
	s.mu.Unlock()
	if !retained {
		t.Fatal("unrelated credential change replaced an active inbound")
	}
	if _, err := conn.Write([]byte("pong")); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, buffer); err != nil || string(buffer) != "pong" {
		t.Fatalf("existing session interrupted: %v", err)
	}
	if err := s.RemoveUser(t.Context(), user.Email); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("revoked TLS session stayed open")
	}
	s.mu.Lock()
	leaked := len(s.active) + len(s.connections)
	s.mu.Unlock()
	if leaked != 0 {
		t.Fatal("closed connection retained")
	}
	if s.GetUsersCount(t.Context()) != 0 {
		t.Fatal("revoked user retained")
	}
}
