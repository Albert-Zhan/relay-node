//go:build with_anytls

package anytls

import (
	"context"
	"sync"
	"time"

	anysession "github.com/anytls/sing-anytls/session"
	sbuf "github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/signal"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

func (s *Server) handleUDP(parent context.Context, stream *anysession.Stream, version2 bool, dispatcher routing.Dispatcher) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { stream.SetDeadline(time.Now()) })
	defer stop()
	request := uot.Request{}
	stream.SetReadDeadline(time.Now().Add(s.policy.ForLevel(0).Timeouts.Handshake))
	if version2 {
		r, err := uot.ReadRequest(stream)
		if err != nil {
			return
		}
		request = *r
	}
	uconn := uot.NewConn(stream, request)
	flows := map[M.Socksaddr]*transport.Link{}
	var responses sync.WaitGroup
	var writeMu sync.Mutex
	defer func() {
		cancel()
		for _, link := range flows {
			common.Interrupt(link.Reader)
			common.Interrupt(link.Writer)
		}
		responses.Wait()
	}()
	idle := s.policy.ForLevel(session.InboundFromContext(ctx).User.Level).Timeouts.ConnectionIdle
	stream.SetReadDeadline(time.Time{})
	timer := signal.CancelAfterInactivity(ctx, cancel, idle)
	defer timer.SetTimeout(0)
	buffer := sbuf.NewSize(65535)
	defer buffer.Release()
	for {
		buffer.Reset()
		destination, err := uconn.ReadPacket(buffer)
		if err != nil {
			return
		}
		timer.Update()
		// The pinned core's UDP response reader uses buf.Size. Reject larger
		// requests before forwarding rather than silently truncating round trips.
		if buffer.Len() > buf.Size {
			return
		}
		target, err := destinationFor(destination, xnet.Network_UDP)
		if err != nil {
			return
		}
		link := flows[destination]
		if link == nil {
			// Route every destination separately; a shared UDP link would let later
			// packets bypass target rules and select the first target's outbound.
			if len(flows) >= 64 {
				return
			}
			flowCtx := session.SubContextFromMuxInbound(ctx)
			in := *session.InboundFromContext(ctx)
			flowCtx = session.ContextWithInbound(flowCtx, &in)
			link, err = dispatcher.Dispatch(flowCtx, target)
			if err != nil {
				return
			}
			flows[destination] = link
			responses.Add(1)
			go func(link *transport.Link, source M.Socksaddr) {
				defer responses.Done()
				for {
					packets, readErr := link.Reader.ReadMultiBuffer()
					for _, packet := range packets {
						from := source
						if packet.UDP != nil {
							from = M.ParseSocksaddr(packet.UDP.NetAddr())
						}
						writeMu.Lock()
						writeErr := uconn.WritePacket(sbuf.As(packet.Bytes()), from)
						writeMu.Unlock()
						timer.Update()
						packet.Release()
						if writeErr != nil {
							cancel()
						}
					}
					if readErr != nil {
						return
					}
				}
			}(link, destination)
		}
		packet := buf.NewWithSize(int32(buffer.Len()))
		packet.Write(buffer.Bytes())
		if err := link.Writer.WriteMultiBuffer(buf.MultiBuffer{packet}); err != nil {
			return
		}
	}
}
