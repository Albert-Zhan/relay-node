package audit

import (
	_ "embed"
	"net"
	"strings"
)

// TrackerListRevision identifies the embedded upstream public Tracker snapshot.
const TrackerListRevision = "dfa5b1c2258289bdbee70d06352cca23b9bdac7f"

//go:embed public-trackers.txt
var trackerText string

var trackerExact, trackerSuffix = parsePublicTrackers()

func parsePublicTrackers() (map[string]bool, map[string]bool) {
	exact, suffix := map[string]bool{}, map[string]bool{}
	for _, line := range strings.Split(trackerText, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		full := strings.HasPrefix(line, "full:")
		if full {
			line = strings.TrimPrefix(line, "full:")
		}
		domain, err := Domain(line)
		if err != nil {
			panic("invalid embedded public Tracker domain")
		}
		if full {
			exact[domain] = true
		} else {
			suffix[domain] = true
		}
	}
	return exact, suffix
}

func matchBitTorrent(destination, protocol string) (bool, string) {
	if protocol == "bittorrent" {
		return true, "bittorrent_protocol"
	}
	network, address, ok := strings.Cut(destination, ":")
	if !ok || (network != "tcp" && network != "udp") {
		return false, ""
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false, ""
	}
	domain, err := Domain(host)
	if err != nil {
		return false, ""
	}
	if trackerExact[domain] {
		return true, "public_tracker"
	}
	for domain != "" {
		if trackerSuffix[domain] {
			return true, "public_tracker"
		}
		_, domain, _ = strings.Cut(domain, ".")
	}
	return false, ""
}

// MatchProtocol adds the sniffed application protocol to destination matching.
func (m *Matcher) MatchProtocol(destination, protocol string) (bool, string) {
	if m.Kind == "protocol" {
		return matchBitTorrent(destination, protocol)
	}
	return m.Match(destination), ""
}
