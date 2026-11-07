package certificates

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"io"
	stdlog "log"
	"net/http"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge"
	"github.com/go-acme/lego/v4/challenge/dns01"
	"github.com/go-acme/lego/v4/lego"
	legolog "github.com/go-acme/lego/v4/log"
	"github.com/go-acme/lego/v4/providers/dns/alidns"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/providers/dns/dnspod"
	"github.com/go-acme/lego/v4/registration"
)

// Provider errors may contain request details. Only controlled job results are logged.
func init() { legolog.Logger = stdlog.New(io.Discard, "", 0) }

type account struct {
	Email        string                 `json:"email"`
	Key          string                 `json:"key"`
	Registration *registration.Resource `json:"registration"`
	private      crypto.PrivateKey
}

func (a *account) GetEmail() string                        { return a.Email }
func (a *account) GetPrivateKey() crypto.PrivateKey        { return a.private }
func (a *account) GetRegistration() *registration.Resource { return a.Registration }

type IssueRequest struct {
	Domains  []string
	Provider string
	Config   Config
	Account  []byte
	Current  *Material
	RenewAt  *time.Time
}
type IssueResult struct {
	Material  *Material
	RenewAt   time.Time
	NextCheck time.Time
}
type Issuer interface {
	Process(context.Context, IssueRequest, func([]byte) error) (IssueResult, error)
}
type ACMEIssuer struct{}

type contextTransport struct {
	ctx  context.Context
	base http.RoundTripper
}

type contextBody struct {
	io.ReadCloser
	cancel context.CancelFunc
	stop   func() bool
}

func (b *contextBody) Close() error {
	defer b.cancel()
	defer b.stop()
	return b.ReadCloser.Close()
}
func (t contextTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// Preserve the HTTP client's timeout as well as worker cancellation. Replacing
	// the request context outright would discard the client's deadline.
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(t.ctx, cancel)
	if t.ctx.Err() != nil {
		cancel()
	}
	response, err := t.base.RoundTrip(r.Clone(ctx))
	if err != nil {
		stop()
		cancel()
		return nil, err
	}
	response.Body = &contextBody{ReadCloser: response.Body, cancel: cancel, stop: stop}
	return response, nil
}

type contextProvider struct {
	challenge.Provider
	ctx context.Context
}

func (p contextProvider) Present(domain, token, keyAuth string) error {
	if p.ctx.Err() != nil {
		return p.ctx.Err()
	}
	return p.Provider.Present(domain, token, keyAuth)
}
func (p contextProvider) Timeout() (time.Duration, time.Duration) {
	if timed, ok := p.Provider.(challenge.ProviderTimeout); ok {
		return timed.Timeout()
	}
	return dns01.DefaultPropagationTimeout, dns01.DefaultPollingInterval
}

// CleanUp deliberately retains the provider's own bounded timeout: cancellation
// must not skip removing TXT records already created by this job.
func provider(name string, cfg Config) (challenge.Provider, error) {
	v := cfg.Credentials
	switch name {
	case "cloudflare":
		if v["api_token"] == "" {
			return nil, errors.New("Cloudflare 需要 api_token")
		}
		c := cloudflare.NewDefaultConfig()
		c.AuthToken = v["api_token"]
		c.ZoneToken = v["zone_token"]
		if c.ZoneToken == "" {
			c.ZoneToken = c.AuthToken
		}
		c.PropagationTimeout = 2 * time.Minute
		return cloudflare.NewDNSProviderConfig(c)
	case "alidns":
		if v["access_key"] == "" || v["secret_key"] == "" {
			return nil, errors.New("阿里云需要 access_key 和 secret_key")
		}
		c := alidns.NewDefaultConfig()
		c.APIKey = v["access_key"]
		c.SecretKey = v["secret_key"]
		c.SecurityToken = v["security_token"]
		c.RegionID = "cn-hangzhou"
		c.PropagationTimeout = 2 * time.Minute
		return alidns.NewDNSProviderConfig(c)
	case "dnspod":
		if v["api_key"] == "" {
			return nil, errors.New("DNSPod 需要 api_key（ID,Token）")
		}
		c := dnspod.NewDefaultConfig()
		c.LoginToken = v["api_key"]
		c.PropagationTimeout = 2 * time.Minute
		return dnspod.NewDNSProviderConfig(c)
	default:
		return nil, errors.New("DNS 服务商仅支持 cloudflare、alidns、dnspod")
	}
}
func ValidateProvider(name string, cfg Config) error {
	allowed := map[string]map[string]bool{
		"cloudflare": {"api_token": true, "zone_token": true},
		"alidns":     {"access_key": true, "secret_key": true, "security_token": true},
		"dnspod":     {"api_key": true},
	}
	for key := range cfg.Credentials {
		if !allowed[name][key] {
			return errors.New("unknown DNS credential field")
		}
	}
	_, err := provider(name, cfg)
	return err
}

func (ACMEIssuer) Process(ctx context.Context, r IssueRequest, saveAccount func([]byte) error) (IssueResult, error) {
	var out IssueResult
	now := time.Now().UTC()
	a := &account{Email: r.Config.Email}
	if len(r.Account) > 0 {
		if err := json.Unmarshal(r.Account, a); err != nil {
			return out, err
		}
		block, _ := pem.Decode([]byte(a.Key))
		if block == nil {
			return out, errors.New("invalid account key")
		}
		var err error
		a.private, err = x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return out, err
		}
	} else {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return out, err
		}
		a.private = key
		a.Key, err = KeyPEM(key)
		if err != nil {
			return out, err
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return out, err
		}
		if err = saveAccount(raw); err != nil {
			return out, err
		}
	}
	config := lego.NewConfig(a)
	if r.Config.Staging {
		config.CADirURL = lego.LEDirectoryStaging
	}
	config.Certificate.KeyType = certcrypto.EC256
	config.Certificate.Timeout = 3 * time.Minute
	config.HTTPClient = &http.Client{Timeout: 30 * time.Second, Transport: contextTransport{ctx: ctx, base: http.DefaultTransport}}
	client, err := lego.NewClient(config)
	if err != nil {
		return out, err
	}
	if a.Registration == nil {
		a.Registration, err = client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
		if err != nil {
			return out, err
		}
		raw, e := json.Marshal(a)
		if e != nil {
			return out, e
		}
		if e = saveAccount(raw); e != nil {
			return out, e
		}
	}
	var replaces string
	if r.Current != nil {
		leaf, _, e := Validate(*r.Current, r.Domains, now)
		// An expired certificate still provides renewal identifiers and its key.
		if e != nil {
			block, _ := pem.Decode([]byte(r.Current.Fullchain))
			if block != nil {
				leaf, _ = x509.ParseCertificate(block.Bytes)
			}
		}
		if leaf != nil {
			due := FallbackRenewAt(leaf)
			ri, e := client.Certificate.GetRenewalInfo(certificate.RenewalInfoRequest{Cert: leaf})
			if e == nil && ri != nil && !ri.SuggestedWindow.End.Before(ri.SuggestedWindow.Start) && ri.SuggestedWindow.End.Before(leaf.NotAfter) {
				if r.RenewAt != nil && !r.RenewAt.Before(ri.SuggestedWindow.Start) && !r.RenewAt.After(ri.SuggestedWindow.End) {
					due = *r.RenewAt
				} else if selected := ri.ShouldRenewAt(now, 365*24*time.Hour); selected != nil {
					due = *selected
				}
				replaces, _ = certificate.MakeARICertID(leaf)
			}
			out.RenewAt = due
			out.NextCheck = now.Add(6 * time.Hour)
			if ri != nil && ri.RetryAfter > 0 && ri.RetryAfter < 6*time.Hour {
				out.NextCheck = now.Add(max(ri.RetryAfter, time.Minute))
			}
			if due.Before(out.NextCheck) {
				out.NextCheck = due
			}
			if now.Before(due) {
				return out, nil
			}
		}
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	p, err := provider(r.Provider, r.Config)
	if err != nil {
		return out, err
	}
	if err = client.Challenge.SetDNS01Provider(contextProvider{Provider: p, ctx: ctx}, dns01.WrapPreCheck(func(_ string, fqdn, value string, next dns01.PreCheckFunc) (bool, error) {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return next(fqdn, value)
	})); err != nil {
		return out, err
	}
	resource, err := client.Certificate.Obtain(certificate.ObtainRequest{Domains: r.Domains, Bundle: true, ReplacesCertID: replaces})
	if err != nil {
		return out, err
	}
	out.Material = &Material{Fullchain: string(resource.Certificate), PrivateKey: string(resource.PrivateKey)}
	leaf, _, err := Validate(*out.Material, r.Domains, time.Now().UTC())
	if err != nil {
		return out, err
	}
	out.RenewAt = FallbackRenewAt(leaf)
	out.NextCheck = now.Add(time.Hour)
	return out, nil
}
