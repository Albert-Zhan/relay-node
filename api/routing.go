package api

import "github.com/Albert-Zhan/relay-node/common/egress"

type RoutingClient interface {
	GetRouting() (*egress.Bundle, error)
	GetProbeJobs() ([]egress.ProbeJob, error)
	ReportProbeResult(egress.ProbeResult) error
}
