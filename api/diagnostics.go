package api

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp/syntax"
	"strconv"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
)

// HTTPStatusError preserves a response status without including response data.
type HTTPStatusError struct{ StatusCode int }

func (e *HTTPStatusError) Error() string { return fmt.Sprintf("panel returned HTTP %d", e.StatusCode) }

// ResponseCodeError is a panel-level rejection, independent of the HTTP status.
type ResponseCodeError struct{ Code int }

// NodeConfigError contains only controlled configuration guidance, never raw
// panel JSON, user credentials or untrusted response messages.
type NodeConfigError struct{ Reason string }

func (e *NodeConfigError) Error() string { return e.Reason }

// NodeUnavailableError is an explicit panel decision, unlike a network outage.
type NodeUnavailableError struct{ Reason string }

func (e *NodeUnavailableError) Error() string { return e.Reason }

func (e *ResponseCodeError) Error() string {
	return fmt.Sprintf("panel rejected request (code %d)", e.Code)
}

// PanelError exposes bounded diagnostic metadata. Its cause remains available
// through errors.Is/As, but untrusted response text is never formatted in logs.
type PanelError struct {
	NodeID     int
	Operation  string
	StatusCode int
	Reason     string
	cause      error
}

func (e *PanelError) Error() string {
	status := ""
	if e.StatusCode != 0 {
		status = fmt.Sprintf(" HTTP=%d", e.StatusCode)
	}
	return fmt.Sprintf("panel node=%d operation=%s%s: %s", e.NodeID, e.Operation, status, e.Reason)
}

func (e *PanelError) Unwrap() error { return e.cause }

// WrapPanelError is applied at adapter boundaries, including failures before a
// response is available. Only controlled error categories enter the message.
func WrapPanelError(err error, nodeID int, operation string) error {
	if err == nil {
		return nil
	}
	switch err.Error() {
	case NodeNotModified, UserNotModified, RuleNotModified:
		return err
	}
	var wrapped *PanelError
	if errors.As(err, &wrapped) {
		return err
	}
	e := &PanelError{NodeID: nodeID, Operation: operation, Reason: "invalid panel data", cause: err}
	var status *HTTPStatusError
	var code *ResponseCodeError
	var configuration *NodeConfigError
	var unavailable *NodeUnavailableError
	var jsonSyntax *jsontext.SyntacticError
	var jsonType *json.SemanticError
	var regex *syntax.Error
	var number *strconv.NumError
	var network net.Error
	var request *url.Error
	switch {
	case errors.As(err, &configuration):
		e.Reason = configuration.Reason
	case errors.As(err, &unavailable):
		e.Reason = unavailable.Reason
	case errors.As(err, &status):
		e.StatusCode, e.Reason = status.StatusCode, "HTTP request rejected"
	case errors.As(err, &code):
		e.Reason = code.Error()
	case errors.Is(err, context.Canceled):
		e.Reason = "request canceled"
	case errors.Is(err, context.DeadlineExceeded):
		e.Reason = "request deadline exceeded"
	case errors.As(err, &jsonSyntax):
		e.Reason = fmt.Sprintf("invalid JSON at byte %d", jsonSyntax.ByteOffset)
	case errors.As(err, &jsonType):
		e.Reason = fmt.Sprintf("invalid JSON field type at byte %d", jsonType.ByteOffset)
	case errors.As(err, &regex):
		e.Reason = "invalid rule expression"
	case errors.As(err, &number):
		e.Reason = "invalid numeric field"
	case errors.As(err, &network):
		e.Reason = "network request failed"
		if network.Timeout() {
			e.Reason = "network request timed out"
		}
	case errors.As(err, &request):
		e.Reason = "HTTP request failed"
	}
	return e
}

// SafeHost omits credentials, paths, queries and fragments from log fields.
func SafeHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "[invalid host]"
	}
	return u.Scheme + "://" + u.Host
}

// EnableHTTPDiagnostics logs response metadata in place of Resty's wire dump,
// which includes query tokens, authorization headers and complete bodies.
func EnableHTTPDiagnostics(client *resty.Client, info ClientInfo) {
	client.SetDebug(false)
	client.OnAfterResponse(func(_ *resty.Client, response *resty.Response) error {
		log.WithFields(log.Fields{
			"node_id":        info.NodeID,
			"host":           SafeHost(info.APIHost),
			"method":         response.Request.Method,
			"status":         response.StatusCode(),
			"duration":       response.Time(),
			"response_bytes": response.Size(),
		}).Info("Panel HTTP response")
		return nil
	})
}
