package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func checkGrant(t *testing.T, handler http.Handler, public ed25519.PublicKey, code, nonce, want string) grant {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/v1/authorize", strings.NewReader(`{"nonce":"`+nonce+`"}`))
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
	handler := newHandler(func(_ context.Context, hash string) (time.Time, string, error) {
		if hash != codeHash(code) {
			t.Error("lookup received a different hash")
		}
		return expiry, status, nil
	}, private)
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
