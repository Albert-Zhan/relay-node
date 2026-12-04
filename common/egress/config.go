// Package egress defines the versioned, declarative node routing contract.
package egress

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

const Version = 1
const ProbeURL = "https://www.gstatic.com/generate_204"

type Outbound struct {
	ID          uint64 `json:"id"`
	Protocol    string `json:"protocol"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	Username    string `json:"username,omitempty"`
	Password    string `json:"password,omitempty"`
	UUID        string `json:"uuid,omitempty"`
	Flow        string `json:"flow,omitempty"`
	Security    string `json:"security,omitempty"`
	ServerName  string `json:"server_name,omitempty"`
	PublicKey   string `json:"public_key,omitempty"`
	ShortID     string `json:"short_id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	UDP         bool   `json:"udp"`
}

type Rule struct {
	Priority   int    `json:"priority"`
	MatchType  string `json:"match_type"`
	Value      string `json:"value"`
	Network    string `json:"network"`
	Port       string `json:"port,omitempty"`
	OutboundID uint64 `json:"outbound_id"`
}

type Asset struct {
	SHA256  string `json:"sha256"`
	URL     string `json:"url,omitempty"`
	Managed bool   `json:"managed,omitempty"`
}

type Config struct {
	Version           int        `json:"version"`
	Enabled           bool       `json:"enabled"`
	DefaultOutboundID uint64     `json:"default_outbound_id"`
	FailurePolicy     string     `json:"failure_policy"`
	Outbounds         []Outbound `json:"outbounds"`
	Rules             []Rule     `json:"rules"`
	Geosite           *Asset     `json:"geosite,omitempty"`
	GeoIP             *Asset     `json:"geoip,omitempty"`
}

type Bundle struct {
	Revision string `json:"revision"`
	Config   Config `json:"config"`
}

type Health struct {
	OutboundID uint64 `json:"outbound_id"`
	CheckedAt  int64  `json:"checked_at"`
	Ready      bool   `json:"ready"`
	LatencyMS  int64  `json:"latency_ms"`
	HTTPStatus int    `json:"http_status"`
	Error      string `json:"error"`
}

type ProbeJob struct {
	ID        string   `json:"id"`
	ExpiresAt int64    `json:"expires_at"`
	URL       string   `json:"url"`
	Outbound  Outbound `json:"outbound"`
}

type ProbeResult struct {
	JobID  string `json:"job_id"`
	Health Health `json:"health"`
}

func Empty() Config {
	return Config{Version: Version, FailurePolicy: "block", Outbounds: []Outbound{}, Rules: []Rule{}}
}

func (c Config) Clone() Config {
	c.Outbounds = slices.Clone(c.Outbounds)
	c.Rules = slices.Clone(c.Rules)
	if c.Geosite != nil {
		asset := *c.Geosite
		c.Geosite = &asset
	}
	if c.GeoIP != nil {
		asset := *c.GeoIP
		c.GeoIP = &asset
	}
	return c
}

func (c Config) Revision() string {
	raw, _ := json.Marshal(c, json.Deterministic(true))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func Domain(value string) (string, error) {
	value = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(value)), ".")
	value, err := idna.Lookup.ToASCII(value)
	if err != nil || value == "" || len(value) > 253 || strings.ContainsAny(value, "/:@* \\?#") {
		return "", errors.New("invalid domain")
	}
	for _, part := range strings.Split(value, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return "", errors.New("invalid domain")
		}
		for _, ch := range part {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return "", errors.New("invalid domain")
			}
		}
	}
	return value, nil
}

func (o *Outbound) Validate() error {
	if o.ID == 0 || o.Port < 1 || o.Port > 65535 {
		return errors.New("invalid outbound ID or port")
	}
	o.Address = strings.TrimSpace(o.Address)
	if ip, err := netip.ParseAddr(o.Address); err == nil {
		if ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("invalid outbound address")
		}
		o.Address = ip.String()
	} else {
		var err error
		o.Address, err = Domain(o.Address)
		if err != nil {
			return err
		}
	}
	if len(o.Username) > 255 || len(o.Password) > 255 {
		return errors.New("outbound credentials too long")
	}
	switch o.Protocol {
	case "socks":
		if (o.Username == "") != (o.Password == "") || o.UUID != "" || o.Flow != "" || o.Security != "" || o.ServerName != "" || o.PublicKey != "" || o.ShortID != "" || o.Fingerprint != "" {
			return errors.New("invalid SOCKS5 settings")
		}
	case "vless":
		if !regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`).MatchString(o.UUID) || o.Username != "" || o.Password != "" {
			return errors.New("invalid VLESS credentials")
		}
		o.UUID = strings.ToLower(o.UUID)
		if o.Flow != "" && o.Flow != "xtls-rprx-vision" {
			return errors.New("unsupported VLESS flow")
		}
		if o.Security != "tls" && o.Security != "reality" {
			return errors.New("VLESS requires TLS or REALITY")
		}
		var err error
		o.ServerName, err = Domain(o.ServerName)
		if err != nil {
			return errors.New("invalid TLS server name")
		}
		if o.Security == "reality" {
			key, e := base64.RawURLEncoding.DecodeString(o.PublicKey)
			short, se := hex.DecodeString(o.ShortID)
			if e != nil || len(key) != 32 || se != nil || len(short) > 8 || !slices.Contains([]string{"chrome", "firefox", "safari", "edge", "randomized"}, o.Fingerprint) {
				return errors.New("invalid REALITY parameters")
			}
		} else if o.PublicKey != "" || o.ShortID != "" || o.Fingerprint != "" {
			return errors.New("REALITY parameters require REALITY")
		}
	default:
		return errors.New("unsupported outbound protocol")
	}
	return nil
}

func (r *Rule) Validate() error {
	if r.Priority < 0 || r.Priority > 1000000 || !slices.Contains([]string{"tcp", "udp", "tcp,udp"}, r.Network) {
		return errors.New("invalid rule priority or network")
	}
	if len(r.Value) > 253 || strings.TrimSpace(r.Value) == "" {
		return errors.New("invalid rule value")
	}
	var err error
	switch r.MatchType {
	case "domain", "domain_suffix":
		r.Value, err = Domain(r.Value)
	case "ip":
		var ip netip.Addr
		ip, err = netip.ParseAddr(r.Value)
		if err == nil {
			r.Value = ip.Unmap().String()
		}
	case "cidr":
		var prefix netip.Prefix
		prefix, err = netip.ParsePrefix(r.Value)
		if err == nil {
			r.Value = prefix.Masked().String()
		}
	case "geosite", "geoip":
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9@!_-]{0,127}$`).MatchString(r.Value) {
			err = errors.New("invalid geosite category")
		}
	default:
		err = errors.New("unsupported rule match type")
	}
	if err != nil {
		return err
	}
	if r.Port != "" {
		if len(r.Port) > 128 {
			return errors.New("invalid ports")
		}
		for _, part := range strings.Split(r.Port, ",") {
			ends := strings.Split(part, "-")
			if len(ends) > 2 {
				return errors.New("invalid ports")
			}
			previous := 0
			for _, end := range ends {
				n, e := strconv.Atoi(end)
				if e != nil || n < 1 || n > 65535 || n < previous {
					return errors.New("invalid ports")
				}
				previous = n
			}
		}
	}
	return nil
}

func (c *Config) Validate() error {
	if c.Version != Version || (c.FailurePolicy != "block" && c.FailurePolicy != "direct") || len(c.Outbounds) > 16 || len(c.Rules) > 256 {
		return errors.New("invalid routing version, failure policy or size")
	}
	if !c.Enabled && (len(c.Outbounds) > 0 || len(c.Rules) > 0 || c.DefaultOutboundID != 0 || c.Geosite != nil || c.GeoIP != nil) {
		return errors.New("disabled routing must be empty")
	}
	seen := map[uint64]bool{0: true}
	for i := range c.Outbounds {
		o := &c.Outbounds[i]
		if seen[o.ID] {
			return errors.New("duplicate outbound")
		}
		if err := o.Validate(); err != nil {
			return err
		}
		seen[o.ID] = true
	}
	if !seen[c.DefaultOutboundID] {
		return errors.New("default outbound not found")
	}
	geosite, geoip := false, false
	for i := range c.Rules {
		r := &c.Rules[i]
		if err := r.Validate(); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
		if !seen[r.OutboundID] {
			return errors.New("rule outbound not found")
		}
		geosite = geosite || r.MatchType == "geosite"
		geoip = geoip || r.MatchType == "geoip"
	}
	slices.SortStableFunc(c.Rules, func(a, b Rule) int { return a.Priority - b.Priority })
	slices.SortFunc(c.Outbounds, func(a, b Outbound) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	if geosite && c.Geosite == nil {
		return errors.New("geosite rules require a pinned asset")
	}
	if geoip && c.GeoIP == nil {
		return errors.New("geoip rules require a pinned asset")
	}
	for _, asset := range []*Asset{c.Geosite, c.GeoIP} {
		if asset == nil {
			continue
		}
		sum, e := hex.DecodeString(asset.SHA256)
		if e != nil || len(sum) != 32 || strings.ToLower(asset.SHA256) != asset.SHA256 {
			return errors.New("invalid Geo asset SHA256")
		}
		if asset.Managed && asset.URL != "" {
			return errors.New("managed assets cannot use an external URL")
		}
		if asset.URL != "" {
			if err := ValidateProbeURL(asset.URL); err != nil {
				return errors.New("asset URL must be public HTTPS")
			}
		}
	}
	return nil
}

// GeoCandidate is a node-scoped, non-active snapshot used to validate a rollout.
type GeoCandidate struct {
	DeploymentID uint64 `json:"deployment_id"`
	Revision     string `json:"revision"`
	ExpiresAt    int64  `json:"expires_at"`
	Config       Config `json:"config"`
}

type GeoPreparation struct {
	DeploymentID uint64 `json:"deployment_id"`
	Revision     string `json:"revision"`
	Error        string `json:"error"`
}

func (c Config) ManagedAssets() []*Asset {
	assets := []*Asset{}
	for _, a := range []*Asset{c.Geosite, c.GeoIP} {
		if a != nil && a.Managed {
			copy := *a
			assets = append(assets, &copy)
		}
	}
	return assets
}

func PrivateIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

func ValidateProbeURL(value string) error {
	u, e := url.Parse(value)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(value) > 1024 || (u.Port() != "" && u.Port() != "443") {
		return errors.New("probe URL must be HTTPS on port 443")
	}
	if ip, e := netip.ParseAddr(u.Hostname()); e == nil {
		if PrivateIP(ip) {
			return errors.New("private probe address")
		}
	} else {
		host, e := Domain(u.Hostname())
		if e != nil || host == "localhost" || strings.HasSuffix(host, ".localhost") || !strings.Contains(host, ".") {
			return errors.New("invalid probe host")
		}
	}
	return nil
}
