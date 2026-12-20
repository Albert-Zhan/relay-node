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

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	box "github.com/sagernet/sing-box/protocol/anytls"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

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

// Xray owns TLS, sockets and policy. sing-box owns the authenticated multiplexed
// session. Only live credentials have an inbound, shared until their last
// connection closes. A long-lived client never pins a snapshot of all users.
type Server struct {
	mu          sync.Mutex
	users       map[string]*protocol.MemoryUser
	passwords   map[[32]byte]*protocol.MemoryUser
	connections map[*connection]bool
	closed      bool
	scheme      []string
	active      map[*protocol.MemoryUser]*activeUser
	policy      policy.Manager
	disableUDP  bool
}

type activeUser struct {
	connections map[*connection]struct{}
	inbound     func() (*box.Inbound, error)
}

// The caller holds s.mu. Construct sing-box outside the server lock.
func (s *Server) attach(c *connection) *activeUser {
	if s.active == nil {
		s.active = make(map[*protocol.MemoryUser]*activeUser)
	}
	group := s.active[c.user]
	if group == nil {
		user := c.user
		group = &activeUser{
			connections: make(map[*connection]struct{}),
			inbound: sync.OnceValues(func() (*box.Inbound, error) {
				opts := option.AnyTLSInboundOptions{PaddingScheme: s.scheme, Users: []option.AnyTLSUser{
					{Name: user.Email, Password: user.Account.(*MemoryAccount).Password},
				}}
				ib, err := box.NewInbound(context.Background(), &bridge{server: s}, log.NewNOPFactory().Logger(), "anytls", opts)
				if err != nil {
					return nil, err
				}
				return ib.(*box.Inbound), nil
			}),
		}
		s.active[user] = group
	}
	group.connections[c] = struct{}{}
	return group
}

type connection struct {
	conn       net.Conn
	dispatcher routing.Dispatcher
	user       *protocol.MemoryUser
	closing    bool // guarded by Server.mu, including the Add/Wait boundary below
	streams    sync.WaitGroup
}

func ValidateConfig(config *ServerConfig) error {
	if len(config.PaddingScheme) == 0 {
		return nil
	}
	if len(strings.Join(config.PaddingScheme, "\n")) > 65535 {
		return fmt.Errorf("invalid AnyTLS padding scheme")
	}
	_, err := box.NewInbound(context.Background(), &bridge{}, log.NewNOPFactory().Logger(), "validate", option.AnyTLSInboundOptions{PaddingScheme: config.PaddingScheme})
	if err != nil {
		return fmt.Errorf("invalid AnyTLS padding scheme: %w", err)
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
	s.scheme = config.PaddingScheme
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
	if group := s.active[user]; group != nil {
		delete(s.active, user)
		for c := range group.connections {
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
	var group *activeUser
	c := &connection{conn: conn, dispatcher: dispatcher}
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
		if group != nil {
			delete(group.connections, c)
			if len(group.connections) == 0 && s.active[c.user] == group {
				delete(s.active, c.user)
			}
		}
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
	if valid {
		group = s.attach(c)
	}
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
	s.mu.Lock()
	if s.closed || c.closing || s.users[c.user.Email] != c.user {
		s.mu.Unlock()
		return net.ErrClosed
	}
	s.mu.Unlock()
	inbound, err := group.inbound()
	if err != nil {
		return err
	}
	// sing-box reads the authentication packet once. Replay its exact digest with
	// zero padding after consuming fragmented padding above, before any frames.
	header[32], header[33] = 0, 0
	inbound.NewConnection(context.WithValue(ctx, sessionKey{}, c), &prefixedConn{conn, header[:]}, adapter.InboundContext{Source: M.SocksaddrFromNet(conn.RemoteAddr())}, nil)
	return nil
}

type prefixedConn struct {
	net.Conn
	prefix []byte
}

func (c *prefixedConn) Read(p []byte) (int, error) {
	if len(c.prefix) == 0 {
		return c.Conn.Read(p)
	}
	n := copy(p, c.prefix)
	c.prefix = c.prefix[n:]
	return n, nil
}

type sessionKey struct{}

// The AnyTLS inbound calls only the two ConnectionRouterEx methods.
type bridge struct {
	adapter.Router
	server *Server
}

func (b *bridge) RouteConnectionEx(ctx context.Context, conn net.Conn, meta adapter.InboundContext, closeFn N.CloseHandlerFunc) {
	b.forward(ctx, conn, nil, meta, closeFn)
}
func (b *bridge) RoutePacketConnectionEx(ctx context.Context, conn N.PacketConn, meta adapter.InboundContext, closeFn N.CloseHandlerFunc) {
	b.forward(ctx, nil, conn, meta, closeFn)
}
func (b *bridge) forward(parent context.Context, stream net.Conn, packets N.PacketConn, meta adapter.InboundContext, closeFn N.CloseHandlerFunc) {
	if closeFn != nil {
		defer closeFn(nil)
	}
	if stream != nil {
		defer stream.Close()
	} else {
		defer packets.Close()
	}
	s := b.server
	c := parent.Value(sessionKey{}).(*connection)
	s.mu.Lock()
	user := c.user
	valid := !s.closed && !c.closing && meta.User == user.Email && s.users[user.Email] == user
	if valid {
		c.streams.Add(1)
	}
	s.mu.Unlock()
	if !valid {
		return
	}
	defer c.streams.Done()
	dispatcher := c.dispatcher
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// Each logical request needs separate routing, sniffing and statistics state.
	ctx = session.SubContextFromMuxInbound(ctx)
	in := &session.Inbound{}
	if original := session.InboundFromContext(ctx); original != nil {
		*in = *original
	}
	in.User, in.Name, in.CanSpliceCopy = user, "anytls", 3
	ctx = session.ContextWithInbound(ctx, in)
	if packets != nil {
		if s.disableUDP {
			N.ReportHandshakeFailure(packets, fmt.Errorf("UDP is disabled"))
			return
		}
		if N.ReportHandshakeSuccess(packets) == nil {
			s.handleUDP(ctx, packets, dispatcher)
		}
		return
	}
	stop := context.AfterFunc(ctx, func() { stream.SetDeadline(time.Now()) })
	defer stop()
	target, err := destinationFor(meta.Destination, xnet.Network_TCP)
	if err != nil {
		N.ReportHandshakeFailure(stream, err)
		return
	}
	link, err := dispatcher.Dispatch(ctx, target)
	if err != nil {
		N.ReportHandshakeFailure(stream, err)
		return
	}
	defer common.Interrupt(link.Reader)
	defer common.Interrupt(link.Writer)
	if err := N.ReportHandshakeSuccess(stream); err != nil {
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
