package store

import "time"

// Credential and account ciphertexts are never part of an API view.
type Certificate struct {
	ID            uint64     `json:"id"`
	Name          string     `json:"name"`
	Source        string     `json:"source"`
	Domains       string     `json:"-"`
	Provider      string     `json:"provider"`
	ConfigCipher  []byte     `json:"-"`
	AccountCipher []byte     `json:"-"`
	ConfigVersion uint64     `json:"-"`
	Revision      uint64     `json:"revision"`
	Fingerprint   string     `json:"fingerprint"`
	NotBefore     *time.Time `json:"not_before"`
	NotAfter      *time.Time `json:"not_after"`
	RenewAt       *time.Time `json:"renew_at"`
	NextCheckAt   time.Time  `json:"next_check_at"`
	Failures      int        `json:"failures"`
	LastError     string     `json:"last_error"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}
type CertificateVersion struct {
	CertificateID uint64 `gorm:"primaryKey"`
	Revision      uint64 `gorm:"primaryKey"`
	Fullchain     string
	KeyCipher     []byte
	Fingerprint   string
	NotBefore     time.Time
	NotAfter      time.Time
	CreatedAt     time.Time
}
type NodeCertificate struct {
	NodeID          uint64     `gorm:"primaryKey" json:"node_id"`
	CertificateID   uint64     `json:"certificate_id"`
	AppliedRevision uint64     `json:"applied_revision"`
	Fingerprint     string     `json:"fingerprint"`
	Status          string     `json:"status"`
	LastError       string     `json:"last_error"`
	ReportedAt      *time.Time `json:"reported_at"`
}
