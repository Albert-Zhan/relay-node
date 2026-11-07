package store

import "time"

type Admin struct {
	ID             uint64
	Name           string
	PasswordHash   string
	SessionVersion int
	CreatedAt      time.Time
}
type Node struct {
	CertificateID     uint64           `gorm:"-" json:"certificate_id"`
	CertificateStatus *NodeCertificate `gorm:"-" json:"certificate_status"`
	ID                uint64           `json:"id"`
	Name              string           `json:"name"`
	Address           string           `json:"address"`
	Protocol          string           `json:"protocol"`
	Enabled           bool             `json:"enabled"`
	SpeedLimit        float64          `json:"speed_limit"`
	TrafficLimit      int64            `json:"traffic_limit"`
	RateMillis        int64            `json:"-"`
	Upload            int64            `json:"upload"`
	Download          int64            `json:"download"`
	APIKeyHash        string           `json:"-"`
	KeyCipher         []byte           `json:"-"`
	SettingsCipher    []byte           `json:"-"`
	AllowedIPs        string           `json:"-"`
	LastSeenAt        *time.Time       `json:"last_seen_at"`
	LastSeenIP        string           `json:"last_seen_ip"`
	CreatedAt         time.Time        `json:"created_at"`
	UpdatedAt         time.Time        `json:"updated_at"`
	DeletedAt         *time.Time       `json:"-"`
}
type User struct {
	ID                uint64     `json:"id"`
	Name              string     `json:"name"`
	Enabled           bool       `json:"enabled"`
	Quota             int64      `json:"quota"`
	Upload            int64      `json:"upload"`
	Download          int64      `json:"download"`
	SpeedLimit        float64    `json:"speed_limit"`
	IPLimit           int        `json:"ip_limit"`
	ExpiresAt         *time.Time `json:"expires_at"`
	CredentialsCipher []byte     `json:"-"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	DeletedAt         *time.Time `json:"-"`
}
type NodeUser struct {
	NodeID  uint64 `gorm:"primaryKey"`
	UserID  uint64 `gorm:"primaryKey"`
	Enabled bool
}
type DailyUsage struct {
	Day      string `gorm:"primaryKey" json:"day"`
	NodeID   uint64 `gorm:"primaryKey" json:"node_id"`
	UserID   uint64 `gorm:"primaryKey" json:"user_id"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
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
