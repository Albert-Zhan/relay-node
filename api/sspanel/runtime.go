package sspanel

import (
	"errors"
	"strings"

	"github.com/XrayR-project/XrayR/api"
)

func (c *APIClient) ReportTrafficBatch(id string, rows []api.UserTraffic) error {
	var out struct {
		OK      bool   `json:"ok"`
		BatchID string `json:"batch_id"`
	}
	if err := c.certificateRequest("POST", "/api/node/v1/traffic", struct {
		BatchID string            `json:"batch_id"`
		Data    []api.UserTraffic `json:"data"`
	}{id, rows}, &out); err != nil {
		return err
	}
	if !out.OK || out.BatchID != id {
		return errors.New("traffic batch was not acknowledged")
	}
	return nil
}
func (c *APIClient) ReportRuntime(status api.RuntimeStatus) error {
	var out struct {
		OK bool `json:"ok"`
	}
	if err := c.certificateRequest("POST", "/api/node/v1/status", status, &out); err != nil {
		return err
	}
	if !out.OK {
		return errors.New("runtime status was not acknowledged")
	}
	return nil
}
func (c *APIClient) FetchedRulesRevision() string { return strings.Trim(c.etag("rules"), "\"") }

func (c *APIClient) FetchedUsersRevision() string { return strings.Trim(c.etag("users"), "\"") }
