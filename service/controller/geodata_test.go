package controller

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
)

type expiringGeoClient struct {
	*fakeAPI
	reports int
}

func (f *expiringGeoClient) GetGeoCandidate() (*egress.GeoCandidate, error) {
	cfg := egress.Config{Version: 1, Enabled: true, FailurePolicy: "block", Rules: []egress.Rule{{MatchType: "geosite", Value: "netflix", Network: "tcp,udp"}}, Geosite: &egress.Asset{SHA256: strings.Repeat("a", 64), Managed: true}}
	return &egress.GeoCandidate{DeploymentID: 1, Revision: cfg.Revision(), Config: cfg, ExpiresAt: time.Now().Unix() + 1}, nil
}

func (*expiringGeoClient) OpenGeoAsset(ctx context.Context, _ string) (io.ReadCloser, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *expiringGeoClient) ReportGeoPreparation(egress.GeoPreparation) error {
	f.reports++
	return nil
}

func TestExpiredGeoPreparationLeaseDoesNotReportVersionFailure(t *testing.T) {
	t.Setenv("XRAY_LOCATION_ASSET", t.TempDir())
	c, _, client := trafficController(t)
	c.ctx = t.Context()
	geo := &expiringGeoClient{fakeAPI: client}
	c.apiClient = geo
	c.nodeInfo = &api.NodeInfo{GeodataVersion: 1}
	if receipt := c.prepareGeo(nil); receipt != nil || geo.reports != 0 {
		t.Fatal("expired preparation caused a deployment failure", receipt, geo.reports)
	}
	if c.ctx.Err() != nil {
		t.Fatal("test cancelled the node instead of its preparation lease")
	}
}
