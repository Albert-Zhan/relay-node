package api

import "time"

// ManagedTrafficClient is used only when the panel advertises version 1.
type ManagedTrafficClient interface {
	ReportTrafficBatch(string, []UserTraffic) error
}
type RuntimeClient interface {
	ReportRuntime(RuntimeStatus) error
	FetchedRulesRevision() string
}
type RuntimeStatus struct {
	ObservedAt            int64      `json:"observed_at"`
	State                 string     `json:"state"`
	ListenerReady         bool       `json:"listener_ready"`
	AppliedConfigRevision string     `json:"applied_config_revision"`
	RulesDisabled         bool       `json:"rules_disabled"`
	AppliedRulesRevision  string     `json:"applied_rules_revision"`
	XrayrVersion          string     `json:"xrayr_version"`
	CoreVersion           string     `json:"core_version"`
	ReportInterval        int        `json:"report_interval"`
	PendingBatches        int64      `json:"pending_batches"`
	PendingBytes          int64      `json:"pending_bytes"`
	UnsavedBytes          int64      `json:"unsaved_bytes"`
	OldestPendingAt       *time.Time `json:"oldest_pending_at"`
	StorageBytes          int64      `json:"storage_bytes"`
	LastError             string     `json:"last_error"`
	TrafficError          string     `json:"traffic_error"`
	StorageError          string     `json:"storage_error"`
}

var RuntimeVersion = "dev"
