package sspanel

import (
	"errors"
	"net/http"
	"time"

	"github.com/Albert-Zhan/relay-node/common/egress"
)

var errRoutingNotModified = errors.New("routing not modified")

func (c *APIClient) GetRouting() (*egress.Bundle, error) {
	c.state.mu.RLock()
	cached := c.state.routing
	c.state.mu.RUnlock()
	headers := http.Header{}
	if cached != nil {
		headers.Set("If-None-Match", "\""+cached.Revision+"\"")
	}
	var bundle egress.Bundle
	err := c.certificateRequestHeaders(http.MethodGet, "/api/node/v1/routing", nil, &bundle, headers)
	if errors.Is(err, errRoutingNotModified) {
		if cached == nil {
			return nil, errors.New("routing cache missing")
		}
		return cached, nil
	}
	if err != nil {
		return nil, err
	}
	if err = bundle.Config.Validate(); err != nil || bundle.Revision != bundle.Config.Revision() {
		return nil, errors.New("invalid routing snapshot or digest")
	}
	c.state.mu.Lock()
	c.state.routing = &bundle
	c.state.mu.Unlock()
	return &bundle, nil
}
func (c *APIClient) GetProbeJobs() ([]egress.ProbeJob, error) {
	var result struct {
		Items []egress.ProbeJob `json:"items"`
	}
	if err := c.certificateRequest(http.MethodGet, "/api/node/v1/probe-jobs", nil, &result); err != nil {
		return nil, err
	}
	if len(result.Items) > 4 {
		return nil, errors.New("too many probe jobs")
	}
	for _, job := range result.Items {
		if len(job.ID) != 64 || job.ExpiresAt > time.Now().Add(15*time.Minute).Unix() || egress.ValidateProbeURL(job.URL) != nil {
			return nil, errors.New("invalid probe job")
		}
	}
	return result.Items, nil
}
func (c *APIClient) ReportProbeResult(result egress.ProbeResult) error {
	var out struct {
		OK    bool   `json:"ok"`
		JobID string `json:"job_id"`
	}
	if err := c.certificateRequest(http.MethodPost, "/api/node/v1/probe-results", result, &out); err != nil {
		return err
	}
	if !out.OK || out.JobID != result.JobID {
		return errors.New("probe result was not acknowledged")
	}
	return nil
}
