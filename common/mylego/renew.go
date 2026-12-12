package mylego

import (
	"crypto/x509"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
)

// A cached leaf outside the renewal window requires neither an ACME connection
// nor a DNS provider. Do not generate an account just to inspect the expiry.
func (l *LegoCMD) renew() (bool, error) {
	cert, err := NewCertificatesStorage(l.path).ReadCertificate(l.C.CertDomain)
	if err != nil {
		return false, err
	}
	if !needRenewal(cert, 30) {
		return false, nil
	}
	if err = l.obtain(certcrypto.ExtractDomains(cert), true); err != nil {
		return false, err
	}
	return true, nil
}

func needRenewal(cert *x509.Certificate, days int) bool {
	return days < 0 || int(time.Until(cert.NotAfter).Hours()/24) <= days
}
