package mydispatcher

import (
	"context"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
	"github.com/xtls/xray-core/app/dispatcher"
	"github.com/xtls/xray-core/app/dns"
	"github.com/xtls/xray-core/app/policy"
	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/app/stats"
	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/transport"
)

type btProbeOutbound struct {
	outbound.Handler
	entered chan bool
}

func (*btProbeOutbound) Tag() string  { return "probe" }
func (*btProbeOutbound) Start() error { return nil }
func (*btProbeOutbound) Close() error { return nil }
func (h *btProbeOutbound) Dispatch(_ context.Context, link *transport.Link) {
	h.entered <- true
	common.Close(link.Writer)
	common.Interrupt(link.Reader)
}

func TestCoreSniffingBitTorrentTCPAndUTPUsesNodePolicy(t *testing.T) {
	server, err := core.New(&core.Config{App: []*serial.TypedMessage{
		serial.ToTypedMessage(&dispatcher.Config{}), serial.ToTypedMessage(&Config{}),
		serial.ToTypedMessage(&dns.Config{}), serial.ToTypedMessage(&policy.Config{}),
		serial.ToTypedMessage(&stats.Config{}), serial.ToTypedMessage(&router.Config{}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	manager := server.GetFeature(Type()).(*DefaultDispatcher)
	user := api.UserInfo{UID: 7, UUID: "bt-test"}
	key := api.UserTag("managed", user)
	users := []api.UserInfo{user}
	if err := manager.Limiter.AddInboundLimiter("managed", 0, &users, nil); err != nil {
		t.Fatal(err)
	}
	if err := manager.SetUserAccess("managed", []string{key}); err != nil {
		t.Fatal(err)
	}
	probe := &btProbeOutbound{entered: make(chan bool, 10)}
	if err := manager.AddHandler(context.Background(), probe); err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	routingDispatcher := server.GetFeature(routing.DispatcherType()).(routing.Dispatcher)
	utp := make([]byte, 20)
	utp[0] = 0x41
	for _, tc := range []struct {
		name, target, action, reason string
		payload                      []byte
		sniff, allowed               bool
	}{
		{"tcp-bt", "tcp:192.0.2.1:6881", "block", "bittorrent_protocol", append([]byte{19}, []byte("BitTorrent protocol")...), true, false},
		{"udp-utp", "udp:192.0.2.1:12345", "block", "bittorrent_protocol", utp, true, false},
		{"tracker-without-sniffing", "tcp:bttracker.debian.org:443", "block", "public_tracker", []byte("request"), false, false},
		{"log-only", "tcp:192.0.2.1:6881", "log", "bittorrent_protocol", append([]byte{19}, []byte("BitTorrent protocol")...), true, true},
		{"disabled", "tcp:192.0.2.1:6881", "", "", append([]byte{19}, []byte("BitTorrent protocol")...), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var rules []api.DetectRule
			if tc.action != "" {
				matcher, err := audit.Compile("protocol", "bittorrent", tc.action)
				if err != nil {
					t.Fatal(err)
				}
				rules = []api.DetectRule{{ID: 9, Matcher: matcher, Action: tc.action}}
			}
			if err := manager.RuleManager.UpdateRule("managed", rules); err != nil {
				t.Fatal(err)
			}
			base := context.WithValue(context.Background(), core.XrayKey(1), server)
			ctx, cancel := context.WithTimeout(base, 3*time.Second)
			defer cancel()
			ctx = session.ContextWithInbound(ctx, &session.Inbound{Tag: "managed", User: &protocol.MemoryUser{Email: key}})
			ctx = session.ContextWithContent(ctx, &session.Content{SniffingRequest: session.SniffingRequest{Enabled: tc.sniff, OverrideDestinationForProtocol: []string{"http", "tls", "quic"}}})
			dest, err := xnet.ParseDestination(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			link, err := routingDispatcher.Dispatch(ctx, dest)
			if err != nil {
				t.Fatal(err)
			}
			defer common.Close(link.Writer)
			defer common.Interrupt(link.Reader)
			link.Writer.WriteMultiBuffer(buf.MultiBuffer{buf.FromBytes(tc.payload)})
			done := make(chan error, 1)
			go func() { data, err := link.Reader.ReadMultiBuffer(); buf.ReleaseMulti(data); done <- err }()
			select {
			case <-done:
			case <-ctx.Done():
				t.Fatal("core dispatch did not finish")
			}
			select {
			case <-probe.entered:
				if !tc.allowed {
					t.Fatal("blocked payload reached the outbound")
				}
			default:
				if tc.allowed {
					t.Fatal("allowed payload did not reach the outbound")
				}
			}
			rows, err := manager.RuleManager.GetDetectResultMode("managed", true)
			if err != nil {
				t.Fatal(err)
			}
			if tc.action == "" {
				if len(*rows) != 0 {
					t.Fatal("disabled rule generated hits")
				}
				return
			}
			if len(*rows) != 1 || (*rows)[0].MatchReason != tc.reason || (*rows)[0].Action != tc.action {
				t.Fatal("core match was not recorded", rows)
			}
		})
	}
}
