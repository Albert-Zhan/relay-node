package relaypanel

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

var errNotModified = errors.New("panel resource not modified")

func (c *APIClient) newRequest(ctx context.Context, method, path string, query url.Values, body []byte) (*http.Request, error) {
	if c.initErr != nil {
		return nil, c.initErr
	}
	if c.MachineID <= 0 {
		return nil, errors.New("missing machine identity")
	}
	u, err := url.Parse(c.APIHost)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("invalid node API host")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || ip.IsLoopback())) {
		return nil, errors.New("node API requires HTTPS outside loopback")
	}
	u.Path, u.RawPath, u.RawQuery = path, "", query.Encode()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid node request")
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("X-Relay-Machine", strconv.Itoa(c.MachineID))
	if c.NodeID > 0 {
		req.Header.Set("X-Relay-Node", strconv.Itoa(c.NodeID))
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

func (c *APIClient) requestJSON(method, path string, body, out any) error {
	_, err := c.doJSON(method, path, nil, body, out, nil)
	return err
}

func (c *APIClient) doJSON(method, path string, query url.Values, body, out any, headers http.Header) (http.Header, error) {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return nil, errors.New("invalid node request body")
		}
	}
	req, err := c.newRequest(c.requestContext(), method, path, query, data)
	if err != nil {
		return nil, err
	}
	if tag := headers.Get("If-None-Match"); tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	res := c.tryControl(req, data)
	if res == nil {
		res, err = c.client.Do(req)
		if c.link != nil && err == nil && method == http.MethodGet && (res.StatusCode == 200 || res.StatusCode == 304) && controlKind(req) != "" {
			c.state.mu.Lock()
			if c.state.checked == nil {
				c.state.checked = map[string]time.Time{}
			}
			c.state.checked[path] = time.Now()
			c.state.mu.Unlock()
		}
	}
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, context.DeadlineExceeded
		}
		return nil, api.WrapPanelError(err, c.NodeID, method+" "+path)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified && method == http.MethodGet && req.Header.Get("If-None-Match") != "" {
		return nil, errNotModified
	}
	if res.StatusCode == http.StatusConflict && method == http.MethodGet && path == "/api/node/v1/certificate" {
		return nil, &api.CertificatePendingError{}
	}
	if res.StatusCode != http.StatusOK {
		// Earlier panels used 401 for a denied node source IP. Never turn a
		// node-scoped refusal into a machine-wide revocation.
		if res.StatusCode == http.StatusUnauthorized && method == http.MethodGet && c.NodeID > 0 {
			return nil, &api.NodeUnavailableError{Reason: "RelayPanel denied node authorization"}
		}
		if res.StatusCode == http.StatusForbidden && method == http.MethodGet {
			var failure struct {
				Code string `json:"code"`
			}
			if json.UnmarshalRead(io.LimitReader(res.Body, 4096), &failure) == nil && (failure.Code == "node_unavailable" || failure.Code == "machine_unavailable") {
				return nil, &api.NodeUnavailableError{Reason: "RelayPanel node is missing, disabled or out of bandwidth"}
			}
		}
		return nil, &api.HTTPStatusError{StatusCode: res.StatusCode}
	}
	var limit int64 = 256 << 10
	switch path {
	case "/api/node/v1/users":
		limit = 64 << 20
	case "/api/node/v1/rules":
		limit = 16 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		return nil, api.WrapPanelError(err, c.NodeID, method+" "+path)
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("panel response exceeds limit")
	}
	if json.Unmarshal(raw, out) != nil {
		return nil, errors.New("invalid node API response")
	}
	return res.Header, nil
}
