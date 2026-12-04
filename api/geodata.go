package api

import (
	"context"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"io"
)

// GeoClient is separate from RoutingClient so older compatible panels keep working.
type GeoClient interface {
	GetGeoCandidate() (*egress.GeoCandidate, error)
	ReportGeoPreparation(egress.GeoPreparation) error
	OpenGeoAsset(context.Context, string) (io.ReadCloser, error)
}
