package license

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testCode = "rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

var testPanelIPs = []netip.Addr{netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("2001:db8::20")}

func testAuthority(t *testing.T, respond func(grant) grant) *Client {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ch challenge
		if err := json.UnmarshalRead(r.Body, &ch); err != nil || r.URL.Path != leasePath || r.Header.Get("Authorization") != "Bearer "+testCode || !slices.Equal(ch.PanelIPs, testPanelIPs) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		now := time.Now().UTC()
		hash := sha256.Sum256([]byte(testCode))
		g := respond(grant{Nonce: ch.Nonce, CodeHash: hex.EncodeToString(hash[:]), Status: "active", PanelIPs: ch.PanelIPs, IssuedAt: now, ValidUntil: now.Add(2 * time.Second)})
		if g.Status == "unavailable" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		payload, _ := json.Marshal(g)
		_ = json.MarshalWrite(w, envelope{Payload: base64.RawURLEncoding.EncodeToString(payload), Signature: base64.RawURLEncoding.EncodeToString(ed25519.Sign(private, payload))})
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, base64.RawURLEncoding.EncodeToString(public))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestRejectsSignedProofForDifferentRequest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		alter func(grant) grant
	}{
		{"replay", func(g grant) grant { g.Nonce = "previous-request"; return g }},
		{"different code", func(g grant) grant { g.CodeHash = strings.Repeat("0", 64); return g }},
		{"unsigned address set", func(g grant) grant { g.PanelIPs = nil; return g }},
		{"different panel addresses", func(g grant) grant { g.PanelIPs = g.PanelIPs[:1]; return g }},
		{"excessive lease", func(g grant) grant { g.ValidUntil = g.IssuedAt.Add(time.Hour); return g }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testAuthority(t, tc.alter)
			if _, _, err := client.Start(t.Context(), testCode, testPanelIPs); !errors.Is(err, errProof) {
				t.Fatalf("Start returned %v", err)
			}
		})
	}
}

func TestSessionExpiresWhenAuthorityIsUnavailable(t *testing.T) {
	var requests atomic.Int32
	client := testAuthority(t, func(g grant) grant {
		if requests.Add(1) > 1 {
			g.Status = "unavailable"
		}
		return g
	})
	started := time.Now()
	ctx, stop, err := client.Start(t.Context(), testCode, testPanelIPs)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), ErrExpired) || !errors.Is(context.Cause(ctx), errUnavailable) || requests.Load() < 2 || time.Since(started) < 1800*time.Millisecond {
			t.Fatalf("expired incorrectly: %v, %d requests", context.Cause(ctx), requests.Load())
		}
	case <-time.After(4 * time.Second):
		t.Fatal("session remained active past its grant")
	}
}

func TestSessionStopsOnSignedDenial(t *testing.T) {
	for _, tc := range []struct {
		status string
		cause  error
	}{
		{"revoked", errRevoked},
		{"panel_ip_mismatch", errPanelIP},
	} {
		t.Run(tc.status, func(t *testing.T) {
			var requests atomic.Int32
			client := testAuthority(t, func(g grant) grant {
				if requests.Add(1) > 1 {
					g.Status = tc.status
				}
				return g
			})
			ctx, stop, err := client.Start(t.Context(), testCode, testPanelIPs)
			if err != nil {
				t.Fatal(err)
			}
			defer stop()
			select {
			case <-ctx.Done():
				if !errors.Is(context.Cause(ctx), tc.cause) {
					t.Fatal(context.Cause(ctx))
				}
			case <-time.After(3 * time.Second):
				t.Fatal("session remained active after a signed denial")
			}
		})
	}
}
