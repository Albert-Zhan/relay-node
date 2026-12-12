package mylego

import (
	"errors"
	"fmt"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/challenge/dns01"
	"github.com/go-acme/lego/v4/challenge/http01"
	"github.com/go-acme/lego/v4/challenge/tlsalpn01"
	"github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/registration"
	"golang.org/x/crypto/acme"
)

func newClient(acc registration.User) (*lego.Client, error) {
	config := lego.NewConfig(acc)
	config.CADirURL = acme.LetsEncryptURL
	config.Certificate = lego.CertificateConfig{KeyType: certcrypto.EC256, Timeout: 30 * time.Second}
	config.UserAgent = "RelayNode"
	return lego.NewClient(config)
}

func (l *LegoCMD) setupChallenges(client *lego.Client) error {
	switch l.C.CertMode {
	case "http":
		return client.Challenge.SetHTTP01Provider(http01.NewProviderServer("", ""))
	case "tls":
		return client.Challenge.SetTLSALPN01Provider(tlsalpn01.NewProviderServer("", ""))
	case "dns":
		provider, err := newDNSProvider(l.C.Provider)
		if err != nil {
			return fmt.Errorf("initialize ACME DNS provider: %w", err)
		}
		return client.Challenge.SetDNS01Provider(provider, dns01.AddDNSTimeout(10*time.Second))
	default:
		return errors.New("ACME requires http, tls or dns challenge mode")
	}
}
