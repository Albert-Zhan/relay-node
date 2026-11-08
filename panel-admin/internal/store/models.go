package store

import "time"

type Admin struct {
	MFAVersion     int64      `gorm:"default:1" json:"-"`
	TOTPCipher     []byte     `json:"-"`
	TOTPEnabledAt  *time.Time `json:"-"`
	TOTPLastStep   int64      `gorm:"default:-1" json:"-"`
	ID             uint64
	Name           string
	PasswordHash   string
	SessionVersion int
	CreatedAt      time.Time
}
type Node struct {
	TrafficResetDay       int              `json:"traffic_reset_day"`
	TrafficCycleStartedAt *time.Time       `json:"traffic_cycle_started_at"`
	NextTrafficResetAt    *time.Time       `json:"next_traffic_reset_at"`
	LastTrafficResetAt    *time.Time       `json:"last_traffic_reset_at"`
	CertificateID         uint64           `gorm:"-" json:"certificate_id"`
	CertificateStatus     *NodeCertificate `gorm:"-" json:"certificate_status"`
	ID                    uint64           `json:"id"`
	Name                  string           `json:"name"`
	Address               string           `json:"address"`
	Protocol              string           `json:"protocol"`
	Enabled               bool             `json:"enabled"`
	SpeedLimit            float64          `json:"speed_limit"`
	TrafficLimit          int64            `json:"traffic_limit"`
	RateMillis            int64            `json:"-"`
	Upload                int64            `json:"upload"`
	Download              int64            `json:"download"`
	APIKeyHash            string           `json:"-"`
	KeyCipher             []byte           `json:"-"`
	SettingsCipher        []byte           `json:"-"`
	AllowedIPs            string           `json:"-"`
	LastSeenAt            *time.Time       `json:"last_seen_at"`
	LastSeenIP            string           `json:"last_seen_ip"`
	CreatedAt             time.Time        `json:"created_at"`
	UpdatedAt             time.Time        `json:"updated_at"`
	DeletedAt             *time.Time       `json:"-"`
}
type User struct {
	NotificationTrafficEpoch int64      `gorm:"default:1" json:"-"`
	ID                       uint64     `json:"id"`
	Name                     string     `json:"name"`
	Enabled                  bool       `json:"enabled"`
	Quota                    int64      `json:"quota"`
	Upload                   int64      `json:"upload"`
	Download                 int64      `json:"download"`
	SpeedLimit               float64    `json:"speed_limit"`
	IPLimit                  int        `json:"ip_limit"`
	ExpiresAt                *time.Time `json:"expires_at"`
	CredentialsCipher        []byte     `json:"-"`
	CreatedAt                time.Time  `json:"created_at"`
	UpdatedAt                time.Time  `json:"updated_at"`
	DeletedAt                *time.Time `json:"-"`
}
type NodeUser struct {
	NodeID  uint64 `gorm:"primaryKey"`
	UserID  uint64 `gorm:"primaryKey"`
	Enabled bool
}
type DailyUsage struct {
	BilledUpload    int64  `json:"billed_upload"`
	BilledDownload  int64  `json:"billed_download"`
	BillingComplete bool   `json:"billing_complete"`
	Day             string `gorm:"primaryKey" json:"day"`
	NodeID          uint64 `gorm:"primaryKey" json:"node_id"`
	UserID          uint64 `gorm:"primaryKey" json:"user_id"`
	Upload          int64  `json:"upload"`
	Download        int64  `json:"download"`
}

func (DailyUsage) TableName() string { return "daily_usage" }

type Audit struct {
	ID        uint64    `json:"id"`
	AdminID   uint64    `json:"admin_id"`
	Action    string    `json:"action"`
	Resource  string    `json:"resource"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"created_at"`
}
type Traffic struct {
	UserID   uint64 `json:"user_id"`
	Upload   int64  `json:"u"`
	Download int64  `json:"d"`
}
type SchemaMigration struct {
	Version   int `gorm:"primaryKey"`
	Checksum  string
	AppliedAt time.Time
}

// Detection logs describe destination rule matches, separate from admin Audits.
type DetectionRule struct {
	ID        uint64     `json:"id"`
	Name      string     `json:"name"`
	MatchType string     `json:"match_type"`
	Value     string     `json:"value"`
	Action    string     `json:"action"`
	Enabled   bool       `json:"enabled"`
	NodeID    uint64     `json:"node_id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"-"`
}
type DetectionLog struct {
	ID          uint64    `json:"id"`
	NodeID      uint64    `json:"node_id"`
	UserID      uint64    `json:"user_id"`
	RuleID      uint64    `json:"rule_id"`
	EventID     string    `json:"event_id"`
	RuleName    string    `json:"rule_name"`
	Destination string    `json:"destination"`
	Action      string    `json:"action"`
	Count       int64     `json:"count"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	CreatedAt   time.Time `json:"created_at"`
}

type TrafficRemainder struct {
	NodeID            uint64 `gorm:"primaryKey"`
	UserID            uint64 `gorm:"primaryKey"`
	UploadRemainder   int64
	DownloadRemainder int64
}
type TrafficReceipt struct {
	BillingPolicyID uint64
	RateMillis      int64
	CollectedAt     *time.Time
	NodeID          uint64 `gorm:"primaryKey"`
	BatchID         string `gorm:"primaryKey"`
	PayloadHash     string
	CreatedAt       time.Time
}
type NodeRuntime struct {
	UsersStatusVersion   int        `json:"users_status_version"`
	AppliedUsersRevision string     `json:"applied_users_revision"`
	UsersError           string     `json:"users_error"`
	AuditStatusVersion   int        `gorm:"-" json:"audit_status_version,omitempty"`
	AuditPendingEvents   int64      `gorm:"-" json:"audit_pending_events,omitempty"`
	AuditPendingHits     int64      `gorm:"-" json:"audit_pending_hits,omitempty"`
	AuditStorageBytes    int64      `gorm:"-" json:"audit_storage_bytes,omitempty"`
	AuditBufferedEvents  int64      `gorm:"-" json:"audit_buffered_events,omitempty"`
	AuditBufferedHits    int64      `gorm:"-" json:"audit_buffered_hits,omitempty"`
	AuditDroppedTotal    int64      `gorm:"-" json:"audit_dropped_total,omitempty"`
	AuditOldestPendingAt *time.Time `gorm:"-" json:"audit_oldest_pending_at,omitempty"`
	AuditLastSuccessAt   *time.Time `gorm:"-" json:"audit_last_success_at,omitempty"`
	AuditLastError       string     `gorm:"-" json:"audit_last_error,omitempty"`
	AuditStorageError    string     `gorm:"-" json:"audit_storage_error,omitempty"`

	NodeID                uint64     `gorm:"primaryKey" json:"node_id"`
	ObservedAt            int64      `json:"observed_at"`
	LastSeenAt            time.Time  `json:"last_seen_at"`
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
