package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json/v2"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const leaseMaximum = 5 * time.Minute

type grant struct {
	Nonce      string       `json:"nonce"`
	CodeHash   string       `json:"code_hash"`
	Status     string       `json:"status"`
	IssuedAt   time.Time    `json:"issued_at"`
	ValidUntil time.Time    `json:"valid_until"`
	PanelIPs   []netip.Addr `json:"panel_ips,omitempty"`
}

func newHandler(lookup func(context.Context, string, []netip.Addr) (time.Time, string, error), key ed25519.PrivateKey) http.Handler {
	router := gin.New()
	router.RedirectTrailingSlash = false
	router.HandleMethodNotAllowed = true
	router.GET("/healthz", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.HEAD("/healthz", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	router.POST("/v1/authorize", func(c *gin.Context) {
		w, r := c.Writer, c.Request
		c.Header("Cache-Control", "no-store")
		var request struct {
			Nonce    string       `json:"nonce"`
			PanelIPs []netip.Addr `json:"panel_ips"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if len(r.Header.Values("Authorization")) != 1 || json.UnmarshalRead(r.Body, &request, json.RejectUnknownMembers(true)) != nil || !validNonce(request.Nonce) {
			http.Error(w, "invalid authorization request", http.StatusBadRequest)
			return
		}
		panelIPs, err := normalizePanelIPs(request.PanelIPs)
		if err != nil {
			http.Error(w, "invalid authorization request", http.StatusBadRequest)
			return
		}
		code, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		encoded, prefixed := strings.CutPrefix(code, codePrefix)
		if !ok || !prefixed || len(encoded) != 43 {
			http.Error(w, "invalid authorization request", http.StatusBadRequest)
			return
		}
		if _, err := base64.RawURLEncoding.Strict().DecodeString(encoded); err != nil {
			http.Error(w, "invalid authorization request", http.StatusBadRequest)
			return
		}
		hash := codeHash(code)
		expiry, status, err := lookup(r.Context(), hash, panelIPs)
		if err != nil {
			http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
			return
		}
		now := time.Now().UTC()
		result := grant{Nonce: request.Nonce, CodeHash: hash, Status: status, IssuedAt: now}
		if status == "active" {
			if !expiry.After(now) {
				result.Status = "expired"
			} else {
				result.PanelIPs = panelIPs
				result.ValidUntil = now.Add(leaseMaximum)
				if expiry.Before(result.ValidUntil) {
					result.ValidUntil = expiry
				}
			}
		}
		payload, err := json.Marshal(result)
		if err != nil {
			http.Error(w, "authorization unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, map[string]string{
			"payload":   base64.RawURLEncoding.EncodeToString(payload),
			"signature": base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, payload)),
		})
	})
	return router
}

func validNonce(nonce string) bool {
	if len(nonce) != 22 {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(nonce)
	return err == nil
}
