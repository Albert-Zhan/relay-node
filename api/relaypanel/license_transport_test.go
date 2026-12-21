package relaypanel

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestLicensedV1Transport(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1"} {
		t.Run(host, func(t *testing.T) {
			ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
			if err != nil {
				if host == "::1" {
					t.Skipf("IPv6 loopback unavailable: %v", err)
				}
				t.Fatal(err)
			}
			origin := "example.com:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
			digest := strings.Repeat("a", 64)
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != origin || r.TLS.ServerName != "example.com" || r.Header.Get("Authorization") != "Bearer test" || r.URL.Query().Has("key") {
					t.Error("incorrect panel domain, SNI or bearer authentication")
				}
				switch r.URL.Path {
				case "/api/node/v1/certificate":
					io.WriteString(w, `{"id":7,"revision":1}`)
				case "/api/node/v1/traffic":
					io.WriteString(w, `{"ok":true,"batch_id":"batch"}`)
				case "/api/node/v1/geodata/assets/" + digest:
					io.WriteString(w, "asset")
				case "/api/node/v1/users":
					http.Redirect(w, r, "/redirected", http.StatusFound)
				default:
					t.Error("unexpected path", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			srv.Listener.Close()
			srv.Listener = ln
			srv.StartTLS()
			defer srv.Close()
			ips := []netip.Addr{netip.MustParseAddr(host)}
			if host == "::1" {
				ips = append([]netip.Addr{netip.MustParseAddr("127.0.0.1")}, ips...)
			}
			c := New(&api.Config{MachineID: 1, APIHost: "https://" + origin, Key: "test", NodeID: 1, PanelIPs: ips})
			clear(ips)
			tr := c.client.Transport.(*http.Transport)
			defer tr.CloseIdleConnections()
			if tr.Proxy != nil {
				t.Fatal("licensed panel transport allows proxying")
			}
			tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			if _, err := c.GetCertificate(&api.CertificateReference{ID: 7, Revision: 1}); err != nil {
				t.Fatal(err)
			}
			if err := c.WithContext(t.Context()).ReportTrafficBatch("batch", []api.UserTraffic{{UID: 1, Upload: 2}}); err != nil {
				t.Fatal(err)
			}
			body, err := c.OpenGeoAsset(t.Context(), digest)
			if err != nil {
				t.Fatal(err)
			}
			body.Close()
			var status *api.HTTPStatusError
			if _, err := c.GetUserList(); !errors.As(err, &status) || status.StatusCode != http.StatusFound {
				t.Fatal("redirect was not rejected", err)
			}
			if conn, err := tr.DialContext(t.Context(), "tcp", "other.invalid:443"); err == nil {
				conn.Close()
				t.Fatal("accepted a different origin")
			}
		})
	}
}

func TestInvalidLicenseBindingDoesNotFallBackToDefaultTransport(t *testing.T) {
	var contacted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { contacted.Store(true) }))
	defer srv.Close()
	c := New(&api.Config{MachineID: 1, APIHost: srv.URL, PanelIPs: []netip.Addr{{}}})
	if _, err := c.GetCertificate(&api.CertificateReference{}); err == nil {
		t.Fatal("accepted an invalid panel address")
	}
	if _, err := c.OpenGeoAsset(t.Context(), strings.Repeat("b", 64)); err == nil {
		t.Fatal("downloaded with an invalid binding")
	}
	if contacted.Load() {
		t.Fatal("panel received a request after binding failed")
	}
}
