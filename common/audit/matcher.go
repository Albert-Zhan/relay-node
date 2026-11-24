// Package audit matches destinations and supplied sniffed protocols, not payloads or HTTPS paths.
package audit

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
)

const MaxRules = 1024
const MaxValue = 4096

type Matcher struct {
	Kind, Value, Action string
	pattern             *regexp.Regexp
	prefix              netip.Prefix
	domainSuffix        string
}

func Compile(kind, value, action string) (*Matcher, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > MaxValue {
		return nil, fmt.Errorf("rule value must contain 1–4096 bytes")
	}
	if action != "block" && action != "log" {
		return nil, fmt.Errorf("invalid rule action")
	}
	m := &Matcher{Kind: kind, Value: value, Action: action}
	var err error
	switch kind {
	case "protocol":
		m.Value = strings.ToLower(value)
		if m.Value != "bittorrent" {
			err = fmt.Errorf("unsupported application protocol")
		}
	case "domain", "domain_suffix":
		m.Value, err = Domain(value)
	case "ip":
		var ip netip.Addr
		ip, err = netip.ParseAddr(value)
		if err == nil && ip.Zone() == "" {
			ip = ip.Unmap()
			m.prefix = netip.PrefixFrom(ip, ip.BitLen())
			m.Value = ip.String()
		} else {
			err = fmt.Errorf("invalid IP")
		}
	case "cidr":
		m.prefix, err = netip.ParsePrefix(value)
		if err == nil {
			if m.prefix.Addr().Is4In6() {
				return nil, fmt.Errorf("use IPv4 CIDR instead of mapped IPv6")
			}
			m.prefix = m.prefix.Masked()
			m.Value = m.prefix.String()
		}
	case "regex":
		m.pattern, err = regexp.Compile(value)
	default:
		err = fmt.Errorf("unsupported match type")
	}
	if err != nil {
		return nil, err
	}
	if kind == "domain_suffix" {
		m.domainSuffix = "." + m.Value
	}
	return m, nil
}
func Domain(value string) (string, error) {
	value, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.ToLower(value), "."))
	if err != nil || len(value) == 0 || len(value) > 253 {
		return "", fmt.Errorf("invalid domain")
	}
	if _, err := netip.ParseAddr(value); err == nil {
		return "", fmt.Errorf("use IP match type for IP addresses")
	}
	for _, part := range strings.Split(value, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return "", fmt.Errorf("invalid domain")
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", fmt.Errorf("invalid domain")
			}
		}
	}
	return value, nil
}

// Target caches parsing for one destination across all rules. It is local to
// one match operation; compiled matchers remain immutable and shareable.
type Target struct {
	raw, host, domain              string
	ip                             netip.Addr
	parsed, ipParsed, domainParsed bool
}

func NewTarget(destination string) Target { return Target{raw: destination} }

func (t *Target) parse() {
	if t.parsed {
		return
	}
	t.parsed = true
	_, address, ok := strings.Cut(t.raw, ":")
	if !ok {
		return
	}
	t.host, _, _ = net.SplitHostPort(address)
}

func (m *Matcher) Match(destination string) bool {
	target := NewTarget(destination)
	return m.MatchTarget(&target)
}

func (m *Matcher) MatchTarget(target *Target) bool {
	if m.Kind == "protocol" {
		matched, _ := matchBitTorrent(target.raw, "")
		return matched
	}
	if m.Kind == "regex" {
		return m.pattern.MatchString(target.raw)
	}
	target.parse()
	if m.Kind == "ip" || m.Kind == "cidr" {
		if !target.ipParsed {
			target.ip, _ = netip.ParseAddr(target.host)
			target.ipParsed = true
		}
		return target.ip.IsValid() && m.prefix.Contains(target.ip.Unmap())
	}
	if !target.domainParsed {
		target.domain, _ = Domain(target.host)
		target.domainParsed = true
	}
	return target.domain != "" && (target.domain == m.Value || m.Kind == "domain_suffix" && strings.HasSuffix(target.domain, m.domainSuffix))
}
