package api_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	log "github.com/sirupsen/logrus"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/api/bunpanel"
	"github.com/XrayR-project/XrayR/api/gov2panel"
	"github.com/XrayR-project/XrayR/api/newV2board"
	"github.com/XrayR-project/XrayR/api/pmpanel"
	"github.com/XrayR-project/XrayR/api/proxypanel"
	"github.com/XrayR-project/XrayR/api/sspanel"
	"github.com/XrayR-project/XrayR/api/v2raysocks"
)

func diagnosticClients(cfg *api.Config) map[string]api.API {
	return map[string]api.API{
		"sspanel": sspanel.New(cfg), "pmpanel": pmpanel.New(cfg), "proxypanel": proxypanel.New(cfg),
		"bunpanel": bunpanel.New(cfg), "v2board": newV2board.New(cfg), "gov2panel": gov2panel.New(cfg), "v2raysocks": v2raysocks.New(cfg),
	}
}

func TestPanelErrorsAreBoundedAndKeepErrorIdentity(t *testing.T) {
	secret := strings.Repeat("private-key-value", 10000)
	err := api.WrapPanelError(errors.New(secret), 7, "fetch_node")
	if strings.Contains(err.Error(), "private-key-value") || len(err.Error()) > 256 {
		t.Fatal("raw error exposed")
	}
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		wrapped := api.WrapPanelError(fmt.Errorf("request URL with %s: %w", secret, cause), 7, "fetch_node")
		if !errors.Is(wrapped, cause) || strings.Contains(wrapped.Error(), "private-key-value") {
			t.Fatal("cancellation identity or redaction lost")
		}
	}
	status := &api.HTTPStatusError{StatusCode: 429}
	var got *api.HTTPStatusError
	if !errors.As(api.WrapPanelError(status, 7, "report_traffic"), &got) || got != status {
		t.Fatal("HTTP status identity lost")
	}
	for _, sentinel := range []string{api.NodeNotModified, api.UserNotModified, api.RuleNotModified} {
		original := errors.New(sentinel)
		if api.WrapPanelError(original, 7, "fetch_node") != original {
			t.Fatal("cache sentinel changed")
		}
	}
	if got := api.SafeHost("https://user:password@example.com/secret-path?token=secret#secret"); got != "https://example.com" {
		t.Fatal(got)
	}
}

func TestAdapterDebugAndErrorsOmitCredentialsAndBodies(t *testing.T) {
	secrets := []string{"api-key-secret", "user-password-secret", "response-uuid-secret", "reality-private-key-secret"}
	for _, malformed := range []bool{false, true} {
		t.Run(fmt.Sprintf("malformed_%v", malformed), func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if !malformed {
					w.WriteHeader(http.StatusBadRequest)
				}
				fmt.Fprintf(w, `{"uuid":%q,"private_key":%q,"data":%q}`, secrets[2], secrets[3], strings.Repeat("large-sensitive-body", 10000))
				if malformed {
					fmt.Fprint(w, " invalid JSON")
				}
			}))
			defer s.Close()
			cfg := &api.Config{APIHost: strings.Replace(s.URL, "://", "://user:"+secrets[1]+"@", 1), NodeID: 7, NodeType: "V2ray", Key: secrets[0]}
			var logs bytes.Buffer
			logger := log.StandardLogger()
			oldOutput, oldLevel := logger.Out, logger.GetLevel()
			logger.SetOutput(&logs)
			logger.SetLevel(log.InfoLevel)
			defer func() { logger.SetOutput(oldOutput); logger.SetLevel(oldLevel) }()
			for name, client := range diagnosticClients(cfg) {
				t.Run(name, func(t *testing.T) {
					logs.Reset()
					client.Debug()
					_, err := client.GetNodeInfo()
					if err == nil {
						t.Fatal("invalid response accepted")
					}
					log.WithError(err).Warn("Panel operation failed")
					text := logs.String()
					for _, secret := range append(secrets, "large-sensitive-body") {
						if strings.Contains(text, secret) {
							t.Fatalf("secret exposed in %s diagnostic", name)
						}
					}
					if len(text) > 2048 || !strings.Contains(text, "node=7") || !strings.Contains(text, "operation=fetch_node") {
						t.Fatalf("missing or unbounded metadata: %s", text)
					}
					if !malformed && !strings.Contains(err.Error(), "400") {
						t.Fatal("HTTP status omitted")
					}
					if !malformed && name != "gov2panel" && !strings.Contains(text, "response_bytes=") {
						t.Fatal("HTTP metadata missing")
					}
				})
			}
		})
	}
}

func TestAdapterTransportFailuresOmitRequestURLs(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	s.Close()
	cfg := &api.Config{APIHost: s.URL + "/private-url-secret", NodeID: 7, NodeType: "V2ray", Key: "api-key-secret", Timeout: 1}
	for name, client := range diagnosticClients(cfg) {
		t.Run(name, func(t *testing.T) {
			_, err := client.GetNodeInfo()
			if err == nil {
				t.Fatal("closed server accepted")
			}
			if strings.Contains(err.Error(), "private-url-secret") || strings.Contains(err.Error(), cfg.Key) {
				t.Fatal("transport error exposed URL or key")
			}
		})
	}
}
