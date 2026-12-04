package api

import (
	"github.com/Albert-Zhan/relay-node/common/egress"
	"time"
)

// ManagedTrafficClient is used only when the panel advertises version 1.
type ManagedTrafficClient interface {
	ReportTrafficBatch(string, []UserTraffic) error
}

// ManagedTimedTrafficClient preserves the durable sample time when supported by the panel.
type ManagedTimedTrafficClient interface {
	ReportTrafficBatchAt(string, []UserTraffic, time.Time) error
}
type UsersRevisionClient interface{ FetchedUsersRevision() string }

type RuntimeClient interface {
	ReportRuntime(RuntimeStatus) error
	FetchedRulesRevision() string
}
type RuntimeStatus struct {
	GeodataVersion           int             `json:"geodata_version,omitempty"`
	AttemptedRoutingRevision string          `json:"attempted_routing_revision,omitempty"`
	RoutingVersion           int             `json:"routing_version,omitempty"`
	AppliedRoutingRevision   string          `json:"applied_routing_revision,omitempty"`
	RoutingError             string          `json:"routing_error,omitempty"`
	RoutingHealth            []egress.Health `json:"routing_health,omitempty"`
	ListenIPVersion          int             `json:"listen_ip_version,omitempty"`
	ListenIP                 string          `json:"listen_ip,omitempty"`
	UsersStatusVersion       int             `json:"users_status_version,omitempty"`
	AppliedUsersRevision     string          `json:"applied_users_revision,omitempty"`
	UsersError               string          `json:"users_error,omitempty"`
	AuditStatusVersion       int             `json:"audit_status_version,omitempty"`
	AuditPendingEvents       int64           `json:"audit_pending_events,omitempty"`
	AuditPendingHits         int64           `json:"audit_pending_hits,omitempty"`
	AuditStorageBytes        int64           `json:"audit_storage_bytes,omitempty"`
	AuditBufferedEvents      int64           `json:"audit_buffered_events,omitempty"`
	AuditBufferedHits        int64           `json:"audit_buffered_hits,omitempty"`
	AuditDroppedTotal        int64           `json:"audit_dropped_total,omitempty"`
	AuditOldestPendingAt     *time.Time      `json:"audit_oldest_pending_at,omitempty"`
	AuditLastSuccessAt       *time.Time      `json:"audit_last_success_at,omitempty"`
	AuditLastError           string          `json:"audit_last_error,omitempty"`
	AuditStorageError        string          `json:"audit_storage_error,omitempty"`

	ObservedAt            int64      `json:"observed_at"`
	State                 string     `json:"state"`
	ListenerReady         bool       `json:"listener_ready"`
	AppliedConfigRevision string     `json:"applied_config_revision"`
	RulesDisabled         bool       `json:"rules_disabled"`
	AppliedRulesRevision  string     `json:"applied_rules_revision"`
	RelayNodeVersion      string     `json:"relay_node_version"`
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
