package mylego

import (
	"errors"

	"github.com/go-acme/lego/v4/challenge"
	"github.com/go-acme/lego/v4/providers/dns/alidns"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/providers/dns/dnspod"
)

func newDNSProvider(name string) (challenge.Provider, error) {
	switch name {
	case "alidns":
		return alidns.NewDNSProvider()
	case "cloudflare":
		return cloudflare.NewDNSProvider()
	case "dnspod":
		return dnspod.NewDNSProvider()
	default:
		return nil, errors.New("unsupported DNS provider; use alidns, cloudflare or dnspod")
	}
}
