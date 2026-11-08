package telegram

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestClientBoundsErrorsAndSecrets(t *testing.T) {
	token := "123456:secret-token-that-must-never-escape"
	for _, tc := range []struct {
		name, body string
		status     int
		network    bool
		code       int
	}{
		{"success", `{"ok":true,"result":{"id":123456,"is_bot":true,"username":"test_bot"}}`, 200, false, 0},
		{"flood", `{"ok":false,"error_code":429,"description":"secret-description","parameters":{"retry_after":30}}`, 429, false, 429},
		{"bad json", `<html>secret-description</html>`, 502, false, 0},
		{"oversize", strings.Repeat("a", (1<<20)+1), 200, false, 0},
		{"network", "", 0, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := Client{Token: token, HTTP: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api.telegram.org" || r.URL.Scheme != "https" || r.Method != "POST" {
					t.Fatal("unexpected endpoint", r.URL.Host)
				}
				if tc.network {
					return nil, errors.New("network error includes " + token)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{}}, nil
			})}}
			var user User
			err := client.Call(context.Background(), "getMe", map[string]any{}, &user)
			if tc.name == "success" {
				if err != nil || user.ID != 123456 {
					t.Fatal(err, user)
				}
				return
			}
			if err == nil || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret-description") {
				t.Fatal("unsafe error", err)
			}
			if tc.code > 0 {
				var api *APIError
				if !errors.As(err, &api) || api.Code != tc.code || api.RetryAfter != 30 {
					t.Fatal(err)
				}
			}
		})
	}
	if err := (&Client{Token: token}).Call(context.Background(), "arbitraryMethod", nil, nil); err == nil {
		t.Fatal("method allowlist bypass")
	}
}
