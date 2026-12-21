package relaypanel

import (
	"github.com/Albert-Zhan/relay-node/api"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestMachineWebSocketUsesLicensedPanelIP(t *testing.T) {
	seen := make(chan string, 1)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Relay-Machine") == "7" && r.Header.Get("Upgrade") == "websocket" {
			seen <- r.Host
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	host := "example.com:" + strings.Split(srv.Listener.Addr().String(), ":")[1]
	c := New(&api.Config{APIHost: "https://" + host, MachineID: 7, Key: strings.Repeat("a", 64), PanelIPs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}})
	c.client.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	c.UseControl(new(ControlLink))
	c.listen(t.Context(), func(Hint) {})
	select {
	case got := <-seen:
		if got != host {
			t.Fatal(got)
		}
	default:
		t.Fatal("did not reach grant-bound address")
	}
}
