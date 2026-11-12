package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIssueRenewRevokeAndCapSignedGrants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test licenses.db")
	store, err := openLicenses(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.db.Close() })
	admin, err := openLicenses(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.db.Close() })
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h := newHandler(store, private)
	check := func(code, want string) grant {
		t.Helper()
		const nonce = "AAAAAAAAAAAAAAAAAAAAAA"
		r := httptest.NewRequest(http.MethodPost, "/v1/authorize", strings.NewReader(`{"nonce":"`+nonce+`"}`))
		r.Header.Set("Authorization", "Bearer "+code)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var reply struct{ Payload, Signature string }
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), code) {
			t.Fatalf("unexpected HTTP response: %d", w.Code)
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply, json.MatchCaseInsensitiveNames(true)); err != nil {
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
	expiry := time.Now().Add(time.Minute).Truncate(time.Second)
	id, code, err := admin.issue(t.Context(), expiry)
	if err != nil {
		t.Fatal(err)
	}
	if g := check(code, "active"); !g.ValidUntil.Equal(expiry) {
		t.Fatal("grant exceeded license expiry", g.ValidUntil, expiry)
	}
	if err := admin.update(t.Context(), id, time.Now().Add(time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if g := check(code, "active"); g.ValidUntil.Sub(g.IssuedAt) != leaseMaximum {
		t.Fatal("incorrect lease cap", g.ValidUntil)
	}
	if err := admin.update(t.Context(), id, time.Now().Add(-time.Second), false); err != nil {
		t.Fatal(err)
	}
	check(code, "expired")
	if err := admin.update(t.Context(), id, time.Now().Add(time.Hour), true); err != nil {
		t.Fatal(err)
	}
	check(code, "revoked")
	if err := admin.update(t.Context(), id, time.Now().Add(time.Hour), false); err == nil {
		t.Fatal("renewal restored a revoked license")
	}
	check("rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "invalid")
}
