package relaypanel

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"io"
	"net/http"
	"strings"
	"time"
)

func (c *APIClient) GetGeoCandidate() (*egress.GeoCandidate, error) {
	var out struct {
		Candidate *egress.GeoCandidate `json:"candidate"`
	}
	if err := c.requestJSON(http.MethodGet, "/api/node/v1/geodata/candidate", nil, &out); err != nil {
		return nil, err
	}
	if out.Candidate != nil {
		x := out.Candidate
		if x.DeploymentID == 0 || x.ExpiresAt > time.Now().Add(time.Hour).Unix()+60 || x.Config.Validate() != nil || x.Config.Revision() != x.Revision {
			return nil, errors.New("invalid Geo candidate")
		}
	}
	return out.Candidate, nil
}
func (c *APIClient) ReportGeoPreparation(in egress.GeoPreparation) error {
	var out struct {
		OK           bool   `json:"ok"`
		DeploymentID uint64 `json:"deployment_id"`
	}
	if err := c.requestJSON(http.MethodPost, "/api/node/v1/geodata/prepared", in, &out); err != nil {
		return err
	}
	if !out.OK || out.DeploymentID != in.DeploymentID {
		return errors.New("Geo preparation was not acknowledged")
	}
	return nil
}
func (c *APIClient) OpenGeoAsset(ctx context.Context, sha string) (io.ReadCloser, error) {
	b, e := hex.DecodeString(sha)
	if e != nil || len(b) != 32 || strings.ToLower(sha) != sha {
		return nil, errors.New("invalid Geo digest")
	}
	req, e := c.newRequest(ctx, http.MethodGet, "/api/node/v1/geodata/assets/"+sha, nil, nil)
	if e != nil {
		return nil, e
	}
	client := *c.client
	client.Timeout = 45 * time.Second
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("Geo panel download failed")
	}
	if res.StatusCode != 200 || res.ContentLength > 16<<20 {
		res.Body.Close()
		return nil, errors.New("Geo panel response rejected")
	}
	return res.Body, nil
}
