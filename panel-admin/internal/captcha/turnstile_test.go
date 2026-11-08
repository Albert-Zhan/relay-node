package captcha

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestTurnstileHostActionExpiryAndSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, host, action string
		age                time.Duration
		ok                 bool
	}{{"valid", "panel.example.com", "register", time.Minute, true}, {"host", "other.example.com", "register", time.Minute, false}, {"action", "panel.example.com", "login", time.Minute, false}, {"expired", "panel.example.com", "register", 6 * time.Minute, false}} {
		t.Run(tc.name, func(t *testing.T) {
			c := Turnstile{Secret: "never-return-this-secret", HTTP: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://challenges.cloudflare.com/turnstile/v0/siteverify" || r.Method != "POST" {
					t.Fatal("untrusted verification target")
				}
				r.ParseForm()
				if r.Form.Get("response") != "token" || r.Form.Get("secret") != "never-return-this-secret" {
					t.Fatal("missing verification input")
				}
				body := `{"success":true,"hostname":"` + tc.host + `","action":"` + tc.action + `","challenge_ts":"` + time.Now().Add(-tc.age).UTC().Format(time.RFC3339) + `"}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}}
			err := c.Verify(context.Background(), "token", "192.0.2.1", "panel.example.com", "register")
			if (err == nil) != tc.ok {
				t.Fatal(err)
			}
			if err != nil && strings.Contains(err.Error(), c.Secret) {
				t.Fatal("secret exposed")
			}
		})
	}
	if err := (Turnstile{}).Verify(context.Background(), "", "", "", "register"); err != ErrChallenge {
		t.Fatal(err)
	}
}
