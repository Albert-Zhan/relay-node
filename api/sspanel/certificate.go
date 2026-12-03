package sspanel

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"github.com/Albert-Zhan/relay-node/api"
)

func (c *APIClient) certificateRequest(method, path string, body any, out any) error {
	return c.certificateRequestHeaders(method, path, body, out, nil)
}
func (c *APIClient) certificateRequestHeaders(method, path string, body any, out any, headers http.Header) error {
	if c.initErr != nil {
		return c.initErr
	}
	u, err := url.Parse(c.APIHost)
	if err != nil || u.Host == "" {
		return errors.New("invalid managed node API host")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback())) {
		return errors.New("managed node APIs require HTTPS (loopback HTTP is only for local development)")
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	var data []byte
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return errors.New("invalid managed node request")
		}
	}
	ctx := c.requestContext()
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid managed node request")
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	for key, values := range headers {
		req.Header[key] = values
	}
	hc := c.client.GetClient()
	client := &http.Client{Timeout: hc.Timeout, Transport: hc.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("managed node panel request failed")
	}
	defer res.Body.Close()
	if res.StatusCode == 409 && method == http.MethodGet && path == "/api/node/v1/certificate" {
		return &api.CertificatePendingError{}
	}
	if res.StatusCode == http.StatusNotModified && method == http.MethodGet && path == "/api/node/v1/routing" {
		return errRoutingNotModified
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("managed node API returned HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (256<<10)+1))
	if err != nil || len(raw) > 256<<10 {
		return errors.New("managed node response exceeds limit or cannot be read")
	}
	if json.Unmarshal(raw, out) != nil {
		return errors.New("invalid managed node response")
	}
	return nil
}
func (c *APIClient) GetCertificate(ref *api.CertificateReference) (*api.CertificateBundle, error) {
	var bundle api.CertificateBundle
	if err := c.certificateRequest(http.MethodGet, "/api/node/v1/certificate", nil, &bundle); err != nil {
		return nil, err
	}
	if bundle.ID != ref.ID || bundle.Revision < ref.Revision || bundle.Revision == 0 {
		return nil, errors.New("managed certificate revision does not match node configuration")
	}
	return &bundle, nil
}
func (c *APIClient) ReportCertificateStatus(status api.CertificateStatus) error {
	var result struct {
		OK bool `json:"ok"`
	}
	if err := c.certificateRequest(http.MethodPost, "/api/node/v1/certificate/status", status, &result); err != nil {
		return err
	}
	if !result.OK {
		return errors.New("certificate status was not acknowledged")
	}
	return nil
}
