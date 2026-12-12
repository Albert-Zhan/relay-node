package relaypanel

import (
	"errors"
	"github.com/Albert-Zhan/relay-node/api"
	"net/http"
)

func (c *APIClient) GetCertificate(ref *api.CertificateReference) (*api.CertificateBundle, error) {
	var bundle api.CertificateBundle
	if err := c.requestJSON(http.MethodGet, "/api/node/v1/certificate", nil, &bundle); err != nil {
		return nil, err
	}
	if bundle.ID != ref.ID || bundle.Revision < ref.Revision || bundle.Revision == 0 {
		return nil, errors.New("managed certificate revision does not match node configuration")
	}
	return &bundle, nil
}
func (c *APIClient) ReportCertificateStatus(status api.CertificateStatus) error {
	var result struct {
		OK bool `json:"ok"`
	}
	if err := c.requestJSON(http.MethodPost, "/api/node/v1/certificate/status", status, &result); err != nil {
		return err
	}
	if !result.OK {
		return errors.New("certificate status was not acknowledged")
	}
	return nil
}
