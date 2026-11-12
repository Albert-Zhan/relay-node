// Package license verifies the signed, short-lived permissions used by RelayNode.
package license

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	codePrefix   = "rn_"
	leasePath    = "/v1/authorize"
	leaseMaximum = 5 * time.Minute
)

var (
	ErrExpired      = errors.New("license expired")
	errRevoked      = errors.New("license revoked")
	errInvalid      = errors.New("license code is invalid")
	errPanelUnbound = errors.New("license has no bound panel IP; ask the issuer to bind the panel addresses")
	errPanelIP      = errors.New("panel IP is not authorized by the license")
	errUnavailable  = errors.New("license service unavailable")
	errProof        = errors.New("invalid signed license response")
)

// BuildURL and BuildPublicKey are populated when building a distributable node.
var BuildURL, BuildPublicKey string

func ValidateCode(code string) error {
	if code == "" {
		return errors.New("LicenseCode is required")
	}
	encoded, ok := strings.CutPrefix(code, codePrefix)
	if !ok || len(encoded) != 43 {
		return errors.New("LicenseCode has an invalid format")
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(encoded); err != nil {
		return errors.New("LicenseCode has an invalid format")
	}
	return nil
}

type Client struct {
	endpoint  string
	publicKey ed25519.PublicKey
	http      *http.Client
}

func NewClient(origin, publicKey string) (*Client, error) {
	if origin == "" || publicKey == "" {
		return nil, errors.New("license service URL and public key must be set at build time")
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("license service URL must be an HTTPS origin")
	}
	if u.Scheme != "https" {
		ip, _ := netip.ParseAddr(u.Hostname())
		if u.Scheme != "http" || !ip.IsLoopback() {
			return nil, errors.New("license service URL must use HTTPS outside loopback")
		}
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("license public key must be an Ed25519 key encoded as base64url")
	}
	u.Path = leasePath
	return &Client{endpoint: u.String(), publicKey: key, http: &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}, nil
}

type challenge struct {
	Nonce    string       `json:"nonce"`
	PanelIPs []netip.Addr `json:"panel_ips"`
}

type envelope struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}

type grant struct {
	Nonce      string       `json:"nonce"`
	CodeHash   string       `json:"code_hash"`
	Status     string       `json:"status"`
	IssuedAt   time.Time    `json:"issued_at"`
	ValidUntil time.Time    `json:"valid_until"`
	PanelIPs   []netip.Addr `json:"panel_ips"`
}

func (c *Client) authorize(ctx context.Context, code string, panelIPs []netip.Addr) (time.Time, error) {
	var nonceBytes [16]byte
	rand.Read(nonceBytes[:])
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes[:])
	body, err := json.Marshal(challenge{Nonce: nonce, PanelIPs: panelIPs})
	if err != nil {
		return time.Time{}, errProof
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return time.Time{}, errUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+code)
	started := time.Now()
	resp, err := c.http.Do(req)
	if err != nil {
		return time.Time{}, errUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, errUnavailable
	}
	const maxResponse = 4096
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(data) > maxResponse {
		return time.Time{}, errProof
	}
	var reply envelope
	if err := json.Unmarshal(data, &reply); err != nil {
		return time.Time{}, errProof
	}
	payload, payloadErr := base64.RawURLEncoding.Strict().DecodeString(reply.Payload)
	sig, sigErr := base64.RawURLEncoding.Strict().DecodeString(reply.Signature)
	if payloadErr != nil || sigErr != nil || !ed25519.Verify(c.publicKey, payload, sig) {
		return time.Time{}, errProof
	}
	var g grant
	hash := sha256.Sum256([]byte(code))
	if err := json.Unmarshal(payload, &g); err != nil || g.Nonce != nonce || g.CodeHash != hex.EncodeToString(hash[:]) || g.IssuedAt.IsZero() {
		return time.Time{}, errProof
	}
	switch g.Status {
	case "invalid":
		return time.Time{}, errInvalid
	case "revoked":
		return time.Time{}, errRevoked
	case "expired":
		return time.Time{}, ErrExpired
	case "panel_unbound":
		return time.Time{}, errPanelUnbound
	case "panel_ip_mismatch":
		return time.Time{}, errPanelIP
	case "active":
		if !slices.Equal(g.PanelIPs, panelIPs) {
			return time.Time{}, errProof
		}
		duration := g.ValidUntil.Sub(g.IssuedAt)
		if duration <= 0 || duration > leaseMaximum {
			return time.Time{}, errProof
		}
		// Start before the service issues its grant. The monotonic deadline
		// accounts for time in flight and cannot be extended by a wall-clock change.
		deadline := started.Add(duration)
		if !deadline.After(time.Now()) {
			return time.Time{}, ErrExpired
		}
		return deadline, nil
	default:
		return time.Time{}, errProof
	}
}
