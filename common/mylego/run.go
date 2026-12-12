package mylego

import (
	"errors"
	"fmt"

	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/registration"
)

func (l *LegoCMD) obtain(domains []string, renew bool) error {
	if len(domains) == 0 || domains[0] == "" {
		return errors.New("missing ACME domain")
	}
	storage, err := NewAccountsStorage(l)
	if err != nil {
		return err
	}
	account, err := storage.account(l.C.Email)
	if err != nil {
		return err
	}
	if renew && account.Registration == nil {
		return errors.New("ACME registration missing; restore the account directory before renewal")
	}
	client, err := newClient(account)
	if err != nil {
		return fmt.Errorf("initialize ACME client: %w", err)
	}
	if err = l.setupChallenges(client); err != nil {
		return err
	}
	if account.Registration == nil {
		account.Registration, err = client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
		if err != nil {
			return fmt.Errorf("register ACME account: %w", err)
		}
		if err = storage.Save(account); err != nil {
			return fmt.Errorf("save ACME account: %w", err)
		}
	}
	resource, err := client.Certificate.Obtain(certificate.ObtainRequest{Domains: domains, Bundle: true})
	if err != nil {
		return fmt.Errorf("obtain ACME certificate: %w", err)
	}
	return NewCertificatesStorage(l.path).SaveResource(resource)
}
