package egress

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func socksBridge(t *testing.T, destination string) (int, *atomic.Int32) {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	var count atomic.Int32
	var wg sync.WaitGroup
	var mu sync.Mutex
	connections := []net.Conn{}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			mu.Lock()
			connections = append(connections, c)
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				c.SetDeadline(time.Now().Add(15 * time.Second))
				greeting := make([]byte, 2)
				if _, e := io.ReadFull(c, greeting); e != nil {
					return
				}
				methods := make([]byte, int(greeting[1]))
				if _, e := io.ReadFull(c, methods); e != nil {
					return
				}
				c.Write([]byte{5, 0})
				header := make([]byte, 4)
				if _, e := io.ReadFull(c, header); e != nil {
					return
				}
				size := 0
				switch header[3] {
				case 1:
					size = 4
				case 4:
					size = 16
				case 3:
					n := []byte{0}
					if _, e := io.ReadFull(c, n); e != nil {
						return
					}
					size = int(n[0])
				default:
					return
				}
				target := make([]byte, size+2)
				if _, e := io.ReadFull(c, target); e != nil {
					return
				}
				up, e := net.DialTimeout("tcp", destination, time.Second)
				if e != nil {
					return
				}
				defer up.Close()
				count.Add(1)
				c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
				done := make(chan struct{})
				go func() { io.Copy(up, c); up.Close(); close(done) }()
				io.Copy(c, up)
				c.Close()
				<-done
			}()
		}
	}()
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		for _, c := range connections {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	return l.Addr().(*net.TCPAddr).Port, &count
}

func TestProbeUsesSelectedProxyAndValidatesHTTPS(t *testing.T) {
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "egress probe fixture"}, IPAddresses: []net.IP{net.ParseIP("9.9.9.9")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	keyDER, _ := x509.MarshalECPrivateKey(key)
	cert, e := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			w.Header().Set("Location", "https://127.0.0.1/private")
			w.WriteHeader(302)
		case "/large":
			io.WriteString(w, strings.Repeat("x", (256<<10)+1))
		default:
			w.WriteHeader(204)
		}
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	server.StartTLS()
	defer server.Close()
	port, count := socksBridge(t, server.Listener.Addr().String())
	m := testManager(t)
	pool := x509.NewCertPool()
	parsed, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	pool = x509.NewCertPool()
	pool.AddCert(parsed)
	m.probeTLSConfig = &tls.Config{RootCAs: pool}
	job := ProbeJob{ID: strings.Repeat("a", 64), URL: "https://9.9.9.9/", Outbound: Outbound{ID: 1, Protocol: "socks", Address: "127.0.0.1", Port: port}}
	h := m.Probe(context.Background(), job)
	if !h.Ready || h.HTTPStatus != 204 || count.Load() != 1 {
		t.Fatal("HTTPS probe did not traverse selected SOCKS outbound", h, count.Load())
	}
	job.URL = "https://9.9.9.9/redirect"
	h = m.Probe(context.Background(), job)
	if h.Ready || h.Error != "probe_http_status" || count.Load() != 2 {
		t.Fatal("redirect followed or wrong result", h, count.Load())
	}
	job.URL = "https://9.9.9.9/large"
	h = m.Probe(context.Background(), job)
	if h.Ready || h.Error != "probe_response_failed" {
		t.Fatal("unbounded response accepted", h)
	}
	job.URL = "https://127.0.0.1/"
	h = m.Probe(context.Background(), job)
	if h.Ready || count.Load() != 3 {
		t.Fatal("private probe destination accepted", h)
	}
	m.probeTLSConfig = &tls.Config{RootCAs: x509.NewCertPool()}
	job.URL = "https://9.9.9.9/"
	h = m.Probe(context.Background(), job)
	if h.Ready {
		t.Fatal("invalid TLS certificate accepted")
	}
}
