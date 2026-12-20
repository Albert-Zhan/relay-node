package anytls

import (
	"context"
	"sync"
	"time"

	sbuf "github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/common/signal"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

func (s *Server) handleUDP(parent context.Context, uconn N.PacketConn, dispatcher routing.Dispatcher) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { uconn.SetDeadline(time.Now()) })
	defer stop()
	const maxFlows = 64
	flows := make(map[M.Socksaddr]*transport.Link)
	// One completion per registered flow, including during shutdown. Only
	// the request loop mutates flows, so no map lock is held across I/O.
	retired := make(chan M.Socksaddr, maxFlows)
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

	timer := signal.CancelAfterInactivity(ctx, cancel, idle)
	defer timer.SetTimeout(0)
	// UoT validates the declared length before reading into the buffer.
	// Reserve only what Xray can forward, even on long-lived idle streams.
	buffer := sbuf.NewSize(buf.Size)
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
		// A denied or expired target must go back through admission and
		// routing on its next packet. It no longer consumes one of the slots.
		for len(retired) > 0 {
			delete(flows, <-retired)
		}
		link := flows[destination]
		if link == nil {
			// Route every destination separately; a shared UDP link would let later
			// packets bypass target rules and select the first target's outbound.
			if len(flows) >= maxFlows {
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
				defer func() {
					common.Interrupt(link.Writer)
					retired <- source
				}()
				for {
					packets, readErr := link.Reader.ReadMultiBuffer()
					for _, packet := range packets {
						from := source
						if packet.UDP != nil {
							from = M.ParseSocksaddr(packet.UDP.NetAddr())
						}
						writeMu.Lock()
						out := sbuf.NewSize(int(packet.Len()) + 512)
						out.Resize(512, 0)
						out.Write(packet.Bytes())
						writeErr := uconn.WritePacket(out, from)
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
			// A concurrent route rejection can race this write. Drop this
			// datagram only; the reply worker will retire its destination.
			common.Interrupt(link.Reader)
		}
	}
}
