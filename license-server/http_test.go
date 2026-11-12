package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

var testPanelIPs = []netip.Addr{netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("2001:db8::20")}

func checkGrant(t *testing.T, handler http.Handler, public ed25519.PublicKey, code, nonce, want string, requested ...netip.Addr) grant {
	t.Helper()
	if len(requested) == 0 {
		requested = testPanelIPs
	}
	body, err := json.Marshal(map[string]any{"nonce": nonce, "panel_ips": requested})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/authorize", bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+code)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	var reply struct {
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), code) {
		t.Fatalf("unexpected HTTP response: %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	payload, _ := base64.RawURLEncoding.DecodeString(reply.Payload)
	sig, _ := base64.RawURLEncoding.DecodeString(reply.Signature)
	var g grant
	if err := json.Unmarshal(payload, &g); err != nil || !ed25519.Verify(public, payload, sig) || g.Status != want || g.Nonce != nonce || g.CodeHash != codeHash(code) {
		t.Fatalf("unexpected signed grant: %+v, %v", g, err)
	}
	if want == "active" {
		ips, err := normalizePanelIPs(requested)
		if err != nil || !slices.Equal(g.PanelIPs, ips) {
			t.Fatalf("signed panel IPs = %v, want %v", g.PanelIPs, ips)
		}
	}
	return g
}

func TestGinAuthorizeSignsEachChallengeAndCapsExpiry(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	const code = "rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	expiry := time.Now().Add(time.Minute).Truncate(time.Second)
	status := "active"
	handler := newHandler(func(_ context.Context, hash string, ips []netip.Addr) (time.Time, string, error) {
		if hash != codeHash(code) {
			t.Error("lookup received a different hash")
		}
		if !slices.Equal(ips, testPanelIPs) {
			t.Errorf("lookup received different IPs: %v", ips)
		}
		return expiry, status, nil
	}, private)
	legacy := httptest.NewRequest(http.MethodPost, "/v1/authorize", strings.NewReader(`{"nonce":"AAAAAAAAAAAAAAAAAAAAAA"}`))
	legacy.Header.Set("Authorization", "Bearer "+code)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, legacy)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("legacy request without panel addresses got %d", w.Code)
	}
	const firstNonce = "AAAAAAAAAAAAAAAAAAAAAA"
	const secondNonce = "AQAAAAAAAAAAAAAAAAAAAA"
	if g := checkGrant(t, handler, public, code, firstNonce, "active"); !g.ValidUntil.Equal(expiry) {
		t.Fatal("grant exceeded license expiry", g.ValidUntil, expiry)
	}
	expiry = time.Now().Add(time.Hour)
	if g := checkGrant(t, handler, public, code, secondNonce, "active"); g.ValidUntil.Sub(g.IssuedAt) != leaseMaximum {
		t.Fatal("incorrect lease cap", g.ValidUntil)
	}
	expiry = time.Now().Add(-time.Second)
	checkGrant(t, handler, public, code, firstNonce, "expired")
	status = "revoked"
	checkGrant(t, handler, public, code, secondNonce, "revoked")
}
