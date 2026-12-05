//go:build with_anytls

package anytls

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/anytls/sing-anytls/padding"
	anysession "github.com/anytls/sing-anytls/session"
	"github.com/sagernet/sing/common/atomic"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/signal"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/proxy"
	"github.com/xtls/xray-core/transport/internet/stat"
)

var (
	_ proxy.Inbound     = (*Server)(nil)
	_ proxy.UserManager = (*Server)(nil)
)

func init() {
	common.Must(common.RegisterConfig((*ServerConfig)(nil), func(ctx context.Context, raw interface{}) (interface{}, error) {
		return NewServer(ctx, raw.(*ServerConfig))
	}))
}

// Server reuses sing-anytls framing and session negotiation. Authentication is
// owned here so user updates are synchronized and revoke pooled TLS sessions.
type Server struct {
	mu          sync.Mutex
	users       map[string]*protocol.MemoryUser
	passwords   map[[32]byte]*protocol.MemoryUser
	connections map[*connection]bool
	closed      bool
	padding     atomic.TypedValue[*padding.PaddingFactory]
	policy      policy.Manager
	disableUDP  bool
}

type connection struct {
	conn    net.Conn
	user    *protocol.MemoryUser
	closing bool // guarded by Server.mu, including the Add/Wait boundary below
	streams sync.WaitGroup
}

func ValidateConfig(config *ServerConfig) error {
	scheme := padding.DefaultPaddingScheme
	if len(config.PaddingScheme) > 0 {
		scheme = []byte(strings.Join(config.PaddingScheme, "\n"))
	}
	if len(scheme) > 65535 || padding.NewPaddingFactory(scheme) == nil {
		return fmt.Errorf("invalid AnyTLS padding scheme")
	}
	return nil
}

func NewServer(ctx context.Context, config *ServerConfig) (*Server, error) {
	if err := ValidateConfig(config); err != nil {
		return nil, err
	}
	s := &Server{users: map[string]*protocol.MemoryUser{}, passwords: map[[32]byte]*protocol.MemoryUser{},
		connections: map[*connection]bool{}, disableUDP: config.DisableUdp,
		policy: core.MustFromContext(ctx).GetFeature(policy.ManagerType()).(policy.Manager)}
	scheme := padding.DefaultPaddingScheme
	if len(config.PaddingScheme) > 0 {
		scheme = []byte(strings.Join(config.PaddingScheme, "\n"))
	}
	padding.UpdatePaddingScheme(scheme, &s.padding)
	return s, nil
}

func (s *Server) Network() []xnet.Network { return []xnet.Network{xnet.Network_TCP} }

func (s *Server) AddUser(_ context.Context, user *protocol.MemoryUser) error {
	if user == nil {
		return fmt.Errorf("invalid AnyTLS user account")
	}
	account, ok := user.Account.(*MemoryAccount)
	if !ok || user.Email == "" || account.Password == "" {
		return fmt.Errorf("invalid AnyTLS user account")
	}
	hash := sha256.Sum256([]byte(account.Password))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return net.ErrClosed
	}
	if s.users[user.Email] != nil || s.passwords[hash] != nil {
		return fmt.Errorf("duplicate AnyTLS user or credential")
	}
	s.users[user.Email], s.passwords[hash] = user, user
	return nil
}

func (s *Server) RemoveUser(_ context.Context, email string) error {
	s.mu.Lock()
	user := s.users[email]
	if user == nil {
		s.mu.Unlock()
		return fmt.Errorf("AnyTLS user does not exist")
	}
	delete(s.users, email)
	delete(s.passwords, sha256.Sum256([]byte(user.Account.(*MemoryAccount).Password)))
	var connections []net.Conn
	for c := range s.connections {
		if c.user == user {
			c.closing = true
			connections = append(connections, c.conn)
		}
	}
	s.mu.Unlock()
	for _, c := range connections {
		c.Close()
	}
	return nil
}

func (s *Server) GetUser(_ context.Context, email string) *protocol.MemoryUser {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.users[email]
}

func (s *Server) GetUsers(context.Context) []*protocol.MemoryUser {
	s.mu.Lock()
	defer s.mu.Unlock()
	users := make([]*protocol.MemoryUser, 0, len(s.users))
	for _, user := range s.users {
		users = append(users, user)
	}
	return users
}

func (s *Server) GetUsersCount(context.Context) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return int64(len(s.users))
}

func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	var connections []net.Conn
	for c := range s.connections {
		c.closing = true
		connections = append(connections, c.conn)
	}
	s.mu.Unlock()
	for _, c := range connections {
		c.Close()
	}
	return nil
}

func (s *Server) Process(ctx context.Context, _ xnet.Network, conn stat.Connection, dispatcher routing.Dispatcher) error {
	c := &connection{conn: conn}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return net.ErrClosed
	}
	s.connections[c] = true
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer func() {
		s.mu.Lock()
		c.closing = true
		delete(s.connections, c)
		s.mu.Unlock()
		cancel()
		conn.Close()
		stop()
		c.streams.Wait()
	}()
	if err := conn.SetReadDeadline(time.Now().Add(s.policy.ForLevel(0).Timeouts.Handshake)); err != nil {
		return err
	}
	// TLS records and TCP reads may split the authentication header and padding.
	var header [34]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return err
	}
	hash := [32]byte(header[:32])
	s.mu.Lock()
	c.user = s.passwords[hash]
	valid := c.user != nil && !c.closing && !s.closed
	s.mu.Unlock()
	if !valid {
		return fmt.Errorf("invalid AnyTLS credential")
	}
	if _, err := io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint16(header[32:]))); err != nil {
		return err
	}
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	ss := anysession.NewServerSession(conn, func(stream *anysession.Stream) {
		s.mu.Lock()
		valid := !s.closed && !c.closing && s.users[c.user.Email] == c.user
		if valid {
			c.streams.Add(1)
		}
		s.mu.Unlock()
		if !valid {
			stream.Close()
			return
		}
		defer c.streams.Done()
		defer stream.Close()
		s.handleStream(ctx, c.user, stream, dispatcher)
	}, &s.padding, logger.NOP())
	ss.Run()
	ss.Close()
	return nil
}

func (s *Server) handleStream(parent context.Context, user *protocol.MemoryUser, stream *anysession.Stream, dispatcher routing.Dispatcher) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { stream.SetDeadline(time.Now()) })
	defer stop()
	// Each logical request needs separate routing, sniffing and statistics state.
	ctx = session.SubContextFromMuxInbound(ctx)
	in := &session.Inbound{}
	if original := session.InboundFromContext(ctx); original != nil {
		*in = *original
	}
	in.User, in.Name, in.CanSpliceCopy = user, "anytls", 3
	ctx = session.ContextWithInbound(ctx, in)
	stream.SetReadDeadline(time.Now().Add(s.policy.ForLevel(user.Level).Timeouts.Handshake))
	destination, err := M.SocksaddrSerializer.ReadAddrPort(stream)
	if err != nil {
		return
	}
	stream.SetReadDeadline(time.Time{})
	if destination.Fqdn == uot.MagicAddress || destination.Fqdn == uot.LegacyMagicAddress {
		if s.disableUDP {
			stream.HandshakeFailure(fmt.Errorf("UDP is disabled"))
			return
		}
		stream.HandshakeSuccess()
		s.handleUDP(ctx, stream, destination.Fqdn == uot.MagicAddress, dispatcher)
		return
	}
	target, err := destinationFor(destination, xnet.Network_TCP)
	if err != nil {
		stream.HandshakeFailure(err)
		return
	}
	link, err := dispatcher.Dispatch(ctx, target)
	if err != nil {
		stream.HandshakeFailure(err)
		return
	}
	defer common.Interrupt(link.Reader)
	defer common.Interrupt(link.Writer)
	if err := stream.HandshakeSuccess(); err != nil {
		return
	}
	timer := signal.CancelAfterInactivity(ctx, cancel, s.policy.ForLevel(user.Level).Timeouts.ConnectionIdle)
	defer timer.SetTimeout(0)
	// Wait for both copy loops before touching the library stream's Close state.
	var copies sync.WaitGroup
	copies.Add(2)
	go func() {
		defer copies.Done()
		defer cancel()
		buf.Copy(buf.NewReader(stream), link.Writer, buf.UpdateActivity(timer))
		common.Close(link.Writer)
	}()
	go func() {
		defer copies.Done()
		defer cancel()
		buf.Copy(link.Reader, buf.NewWriter(stream), buf.UpdateActivity(timer))
	}()
	<-ctx.Done()
	stream.SetDeadline(time.Now())
	common.Interrupt(link.Reader)
	common.Interrupt(link.Writer)
	copies.Wait()
}

func destinationFor(destination M.Socksaddr, network xnet.Network) (xnet.Destination, error) {
	if !destination.IsValid() || destination.Port == 0 {
		return xnet.Destination{}, fmt.Errorf("invalid AnyTLS destination")
	}
	return xnet.Destination{Network: network, Address: xnet.ParseAddress(destination.AddrString()), Port: xnet.Port(destination.Port)}, nil
}
