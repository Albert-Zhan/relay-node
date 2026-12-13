package api

import "time"

type CertificateReference struct {
	Source     string `json:"source"`
	ID         uint64 `json:"id"`
	Revision   uint64 `json:"revision"`
	ServerName string `json:"server_name"`
}
type CertificateBundle struct {
	ID          uint64    `json:"id"`
	Revision    uint64    `json:"revision"`
	Fingerprint string    `json:"fingerprint"`
	NotAfter    time.Time `json:"not_after"`
	Fullchain   string    `json:"fullchain"`
	PrivateKey  string    `json:"private_key"`
}
type CertificateStatus struct {
	ExpiresAt   time.Time `json:"-"` // Local readiness only. Never send to the panel.
	ID          uint64    `json:"id"`
	Revision    uint64    `json:"revision"`
	Fingerprint string    `json:"fingerprint"`
	Status      string    `json:"status"`
}
type CertificateClient interface {
	GetCertificate(*CertificateReference) (*CertificateBundle, error)
	ReportCertificateStatus(CertificateStatus) error
}
type CertificatePendingError struct{ Reason string }

func (e *CertificatePendingError) Error() string {
	if e.Reason != "" {
		return "managed certificate is not ready: " + e.Reason
	}
	return "managed certificate is not ready; waiting for panel issuance or synchronization"
}
