package controller

import (
	"context"
	"errors"
	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"time"
)

func (c *Controller) ensureGeo(ctx context.Context, cfg egress.Config, client api.API) error {
	geo, ok := client.(api.GeoClient)
	if !ok {
		return egress.EnsureResources(ctx, cfg, nil)
	}
	return egress.EnsureResources(ctx, cfg, geo.OpenGeoAsset)
}

type geoReceipt struct {
	result  egress.GeoPreparation
	expires int64
}

// Candidate compilation shares no active routing state. Failed acknowledgements
// retain exactly the same receipt so server-side idempotency remains reliable.
func (c *Controller) prepareGeo(p *geoReceipt) *geoReceipt {
	c.mu.Lock()
	supported := c.nodeInfo != nil && c.nodeInfo.GeodataVersion == 1 && !c.suspended
	identity, tag, allow := c.Identity(), c.Tag, c.config.AllowPrivateIP
	c.mu.Unlock()
	client, ok := c.requestClient(c.ctx).(api.GeoClient)
	if !supported || !ok {
		return p
	}
	if p != nil {
		if time.Now().Unix() > p.expires {
			return nil
		}
		if client.ReportGeoPreparation(p.result) == nil {
			return nil
		}
		return p
	}
	candidate, err := client.GetGeoCandidate()
	if err != nil || candidate == nil || candidate.ExpiresAt <= time.Now().Unix() {
		return nil
	}
	ctx, cancel := context.WithDeadline(c.ctx, time.Unix(candidate.ExpiresAt, 0))
	defer cancel()
	code := ""
	if err := egress.EnsureResources(ctx, candidate.Config, client.OpenGeoAsset); err != nil {
		code = "asset_download_failed"
	} else if c.dispatcher.Egress.Validate(ctx, identity, tag, candidate.Config, allow) != nil {
		code = "candidate_invalid"
	}
	if ctx.Err() != nil {
		// An expired preparation slot is retried on a later poll. It is not a
		// failed resource version and must not roll back the whole deployment.
		return nil
	}
	receipt := &geoReceipt{egress.GeoPreparation{DeploymentID: candidate.DeploymentID, Revision: candidate.Revision, Error: code}, candidate.ExpiresAt}
	if client.ReportGeoPreparation(receipt.result) == nil {
		return nil
	}
	return receipt
}

func (c *Controller) PreflightError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waitingRouting || c.routingError != "" {
		return errors.New("managed routing is not ready; inspect resource digest, categories and local route conflicts")
	}
	if c.waitingCertificate {
		return errors.New("managed certificate is not ready")
	}
	return nil
}
