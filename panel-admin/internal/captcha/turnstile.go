// Package captcha verifies human challenges through the provider's fixed HTTPS endpoint.
package captcha

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var ErrChallenge = errors.New("人机验证无效或已过期，请重新验证")
var ErrUnavailable = errors.New("人机验证服务暂时不可用，请稍后重试")

type Verifier interface {
	Verify(context.Context, string, string, string, string) error
}
type Turnstile struct {
	Secret string
	HTTP   *http.Client
}

var client = &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (t Turnstile) Verify(ctx context.Context, token, ip, hostname, action string) error {
	if token == "" || len(token) > 2048 {
		return ErrChallenge
	}
	data := url.Values{"secret": {t.Secret}, "response": {token}, "remoteip": {ip}}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(data.Encode()))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c := t.HTTP
	if c == nil {
		c = client
	}
	res, err := c.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return ErrUnavailable
	}
	var result struct {
		Success     bool      `json:"success"`
		Hostname    string    `json:"hostname"`
		Action      string    `json:"action"`
		ChallengeTS time.Time `json:"challenge_ts"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return ErrUnavailable
	}
	if !result.Success || !strings.EqualFold(strings.TrimSuffix(result.Hostname, "."), strings.TrimSuffix(hostname, ".")) || result.Action != action || result.ChallengeTS.IsZero() || time.Since(result.ChallengeTS) > 5*time.Minute || result.ChallengeTS.After(time.Now().Add(time.Minute)) {
		return ErrChallenge
	}
	return nil
}
