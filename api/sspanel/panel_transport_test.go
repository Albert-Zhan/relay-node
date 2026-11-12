package sspanel

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/go-resty/resty/v2"
)

func TestPanelTransportPinsIPv6AndKeepsTLSHostname(t *testing.T) {
	v6, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	var redirected atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirected.Store(true)
	}))
	defer other.Close()
	port := strconv.Itoa(v6.Addr().(*net.TCPAddr).Port)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com:"+port || r.TLS.ServerName != "example.com" {
			t.Errorf("panel HTTP Host = %q, TLS SNI = %q", r.Host, r.TLS.ServerName)
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, other.URL, http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	server.Listener.Close()
	server.Listener = v6
	server.StartTLS()
	defer server.Close()

	client := resty.NewWithClient(server.Client()).SetTimeout(3 * time.Second).SetProxy(other.URL)
	cfg := &api.Config{APIHost: "https://example.com:" + port, PanelIPs: []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.IPv6Loopback()}}
	if err := pinPanelTransport(client, cfg); err != nil {
		t.Fatal(err)
	}
	resp, err := client.R().Get(cfg.APIHost + "/probe")
	if err != nil || resp.StatusCode() != http.StatusOK {
		t.Fatalf("licensed IPv6 request failed: %v", err)
	}
	if _, err := client.R().Get(cfg.APIHost + "/redirect"); err == nil {
		t.Fatal("licensed panel followed a redirect")
	}
	if redirected.Load() {
		t.Fatal("an unlicensed proxy or redirect received a panel request")
	}
}
