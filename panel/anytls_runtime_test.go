//go:build with_anytls

package panel

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/mylego"
	anytls "github.com/anytls/sing-anytls"
	"github.com/sagernet/sing/common/logger"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/uot"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/proxy"
)

func anyTLSPanel(t *testing.T, udp bool) (*Panel, *mockState, *Config, func(string) *anytls.Client, *atomic.Int32) {
	t.Helper()
	port := availablePort(t)
	server, state := panelAPI(t, port)
	state.overrides.Store(map[string]any{"sort": 18, "enable_vless": false, "network": "tcp", "security": "tls", "udp": udp})
	https := httptest.NewTLSServer(nil)
	t.Cleanup(https.Close)
	cert := https.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.UpdatePeriodic = 1
	cfg.NodesConfig[0].ControllerConfig.CertConfig = &mylego.CertConfig{CertMode: "file", CertFile: certFile, KeyFile: keyFile}
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	roots := x509.NewCertPool()
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots.AddCert(leaf)
	dials := new(atomic.Int32)
	client := func(password string) *anytls.Client {
		c, err := anytls.NewClient(t.Context(), anytls.ClientConfig{Password: password, Logger: logger.NOP(), DialOut: func(ctx context.Context) (net.Conn, error) {
			dials.Add(1)
			dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: time.Second}, Config: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	return p, state, cfg, client, dials
}

func anyTLSRoundTrip(t *testing.T, client *anytls.Client, destination M.Socksaddr, payload []byte) net.Conn {
	t.Helper()
	conn, err := client.CreateProxy(t.Context(), destination)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write(payload); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		conn.Close()
		t.Fatal("AnyTLS corrupted payload")
	}
	return conn
}

// Publish the rule through the panel so subsequent polls cannot clear it.
// An empty account probes readiness without recording a detection.
func waitForPanelBlock(t *testing.T, p *Panel, state *mockState, pattern, target string) {
	t.Helper()
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	tag := p.controllers[0].Tag
	state.rulePattern.Store(&pattern)
	eventually(t, func() bool {
		return manager.RuleManager.DetectConnection(tag, target, target, "", "")
	})
}

func TestAnyTLSTCPReuseRulesAndAccounting(t *testing.T) {
	p, state, _, newClient, dials := anyTLSPanel(t, true)
	echo := echoServer(t)
	destination := M.SocksaddrFromNet(echo.Addr())
	client := newClient(testUUID)
	payload := bytes.Repeat([]byte("anytls"), 22000) // exceeds the uint16 frame limit
	for range 2 {
		anyTLSRoundTrip(t, client, destination, payload).Close()
	}
	if dials.Load() != 1 {
		t.Fatalf("TLS session was not reused: %d dials", dials.Load())
	}
	waitForPanelBlock(t, p, state, `127\.0\.0\.1`, "tcp:"+echo.Addr().String())
	blocked, err := client.CreateProxy(t.Context(), destination)
	if err == nil {
		blocked.SetDeadline(time.Now().Add(time.Second))
		blocked.Write([]byte("blocked"))
		_, err = blocked.Read(make([]byte, 7))
		blocked.Close()
	}
	if err == nil {
		t.Fatal("AnyTLS bypassed node destination rules")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("blocked destination timed out instead of being rejected")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	var up, down int64
	for _, row := range state.reports {
		up += row.Upload
		down += row.Download
	}
	if up < int64(2*len(payload)) || down != int64(2*len(payload)) {
		t.Fatalf("incorrect AnyTLS traffic: up=%d down=%d", up, down)
	}
}

func anyTLSUDPEcho(t *testing.T) net.PacketConn {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buffer := make([]byte, 65535)
		for {
			n, from, err := conn.ReadFrom(buffer)
			if err != nil {
				return
			}
			conn.WriteTo(buffer[:n], from)
		}
	}()
	t.Cleanup(func() { conn.Close(); <-done })
	return conn
}

func TestAnyTLSUDPOverTCP(t *testing.T) {
	for _, connect := range []bool{false, true} {
		t.Run(map[bool]string{false: "multiple_targets", true: "connected"}[connect], func(t *testing.T) {
			_, _, _, newClient, _ := anyTLSPanel(t, true)
			client := newClient(testUUID)
			first, second := anyTLSUDPEcho(t), anyTLSUDPEcho(t)
			stream, err := client.CreateProxy(t.Context(), uot.RequestDestination(uot.Version))
			if err != nil {
				t.Fatal(err)
			}
			stream.SetDeadline(time.Now().Add(3 * time.Second))
			udp, err := (&uot.Client{}).DialConn(stream, connect, M.SocksaddrFromNet(first.LocalAddr()))
			if err != nil {
				t.Fatal(err)
			}
			defer udp.Close()
			for _, target := range []net.Addr{first.LocalAddr(), second.LocalAddr()} {
				if connect {
					target = first.LocalAddr()
				}
				payload := bytes.Repeat([]byte("u"), 8192) // the pinned core's UDP limit
				if _, err := udp.WriteTo(payload, target); err != nil {
					t.Fatal(err)
				}
				buffer := make([]byte, 65535)
				n, from, err := udp.ReadFrom(buffer)
				if err != nil || !bytes.Equal(buffer[:n], payload) || from.String() != target.String() {
					t.Fatalf("UoT response: bytes=%d from=%v err=%v", n, from, err)
				}
			}
		})
	}
}

func TestAnyTLSRejectsWrongPasswordAndDisabledUDP(t *testing.T) {
	_, _, _, newClient, _ := anyTLSPanel(t, false)
	echo := echoServer(t)
	for _, tc := range []struct {
		name, password string
		target         M.Socksaddr
	}{
		{"wrong_password", "wrong-password", M.SocksaddrFromNet(echo.Addr())},
		{"disabled_udp", testUUID, uot.RequestDestination(uot.Version)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, err := newClient(tc.password).CreateProxy(t.Context(), tc.target)
			if err == nil {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(time.Second))
				conn.Write([]byte("ping"))
				_, err = conn.Read(make([]byte, 4))
			}
			if err == nil {
				t.Fatal("invalid AnyTLS request was accepted")
			}
			if e, ok := err.(net.Error); ok && e.Timeout() {
				t.Fatal("invalid request was not rejected promptly")
			}
		})
	}
}

func TestAnyTLSUOTCannotBypassRulesWithSecondDestination(t *testing.T) {
	p, state, _, newClient, _ := anyTLSPanel(t, true)
	first := anyTLSUDPEcho(t)
	forbidden, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer forbidden.Close()
	addr := forbidden.LocalAddr().String()
	waitForPanelBlock(t, p, state, regexp.QuoteMeta(addr)+"$", "udp:"+addr)
	stream, err := newClient(testUUID).CreateProxy(t.Context(), uot.RequestDestination(uot.Version))
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(time.Second))
	udp, err := (&uot.Client{}).DialConn(stream, false, M.SocksaddrFromNet(first.LocalAddr()))
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	if _, err := udp.WriteTo([]byte("ok"), first.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 64)
	if n, _, err := udp.ReadFrom(buffer); err != nil || string(buffer[:n]) != "ok" {
		t.Fatal("allowed UoT destination failed", err)
	}
	udp.WriteTo([]byte("must-not-arrive"), forbidden.LocalAddr())
	forbidden.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := forbidden.ReadFrom(buffer); err == nil {
		t.Fatal("second UoT destination bypassed node rules")
	}
}

func TestAnyTLSReloadPauseAndRevoke(t *testing.T) {
	p, state, cfg, newClient, _ := anyTLSPanel(t, true)
	echo := echoServer(t)
	target := M.SocksaddrFromNet(echo.Addr())
	conn := anyTLSRoundTrip(t, newClient(testUUID), target, []byte("before"))
	if err := p.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("reload retained an old AnyTLS stream")
	}
	conn.Close()
	client := newClient(testUUID)
	live := anyTLSRoundTrip(t, client, target, []byte("after"))
	defer live.Close()
	c := p.controllers[0]
	// RemoveUser must close the authenticated TLS session, including its pool.
	ibm := p.Server.GetFeature(inbound.ManagerType()).(inbound.Manager)
	handler, err := ibm.GetHandler(t.Context(), c.Tag)
	if err != nil {
		t.Fatal(err)
	}
	users := handler.(proxy.GetInbound).GetInbound().(proxy.UserManager)
	if err := users.RemoveUser(t.Context(), users.GetUsers(t.Context())[0].Email); err != nil {
		t.Fatal(err)
	}
	live.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := live.Read(make([]byte, 1)); err == nil {
		t.Fatal("revocation retained an authenticated AnyTLS session")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("revoked AnyTLS session was not closed")
	}
	if err := p.Reload(cfg); err != nil {
		t.Fatal(err)
	}
	state.disabled.Store(true)
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(state.port.Load())))
	eventually(t, func() bool {
		probe, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err != nil {
			return true
		}
		probe.Close()
		return false
	})
	state.disabled.Store(false)
	resumed := newClient(testUUID)
	eventually(t, func() bool {
		probe, err := resumed.CreateProxy(t.Context(), target)
		if err != nil {
			return false
		}
		defer probe.Close()
		probe.SetDeadline(time.Now().Add(300 * time.Millisecond))
		if _, err := probe.Write([]byte("ping")); err != nil {
			return false
		}
		buffer := make([]byte, 4)
		_, err = io.ReadFull(probe, buffer)
		return err == nil && string(buffer) == "ping"
	})
}
