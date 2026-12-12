package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp/syntax"
	"strconv"
)

// HTTPStatusError preserves a response status without including response data.
type HTTPStatusError struct{ StatusCode int }

func (e *HTTPStatusError) Error() string { return fmt.Sprintf("panel returned HTTP %d", e.StatusCode) }

// NodeConfigError contains only controlled configuration guidance, never raw
// panel JSON, user credentials or untrusted response messages.
type NodeConfigError struct{ Reason string }

func (e *NodeConfigError) Error() string { return e.Reason }

// NodeUnavailableError is an explicit panel decision, unlike a network outage.
type NodeUnavailableError struct{ Reason string }

func (e *NodeUnavailableError) Error() string { return e.Reason }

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
	var configuration *NodeConfigError
	var unavailable *NodeUnavailableError
	var jsonSyntax *jsontext.SyntacticError
	var jsonType *json.SemanticError
	var regex *syntax.Error
	var number *strconv.NumError
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var unknown x509.UnknownAuthorityError
	var network net.Error
	var request *url.Error
	switch {
	case errors.As(err, &configuration):
		e.Reason = configuration.Reason
	case errors.As(err, &unavailable):
		e.Reason = unavailable.Reason
	case errors.As(err, &status):
		e.StatusCode, e.Reason = status.StatusCode, "HTTP request rejected"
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
	case errors.As(err, &dns):
		e.Reason = "panel DNS lookup failed"
	case errors.As(err, &cert), errors.As(err, &unknown), errors.As(err, &record):
		e.Reason = "panel TLS handshake failed"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		e.Reason = "panel connection interrupted"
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
