package api

import (
	"encoding/json/jsontext"
	"net/netip"
	"regexp"

	"github.com/Albert-Zhan/relay-node/common/audit"
)

const (
	UserNotModified = "users not modified"
	NodeNotModified = "node not modified"
	RuleNotModified = "rules not modified"
)

// Config API config
type Config struct {
	APIHost      string
	PanelIPs     []netip.Addr // Resolved addresses verified by the process license.
	NodeID       int
	Key          string
	Timeout      int
	RuleListPath string
}

type NodeInfo struct {
	GeodataVersion     int
	RoutingVersion     int
	ListenIP           string
	AuditRulesVersion  int
	UsersStatusVersion int
	AuditStatusVersion int
	TrafficVersion     int
	TrafficTimeVersion int
	StatusVersion      int
	ConfigRevision     string
	Certificate        *CertificateReference
	DisableUDP         bool
	Authority          string
	NodeType           string // Normalized protocol discovered from the panel.
	NodeID             int
	Port               uint32
	SpeedLimit         uint64 // Bps
	TransportProtocol  string
	Host               string
	Path               string
	EnableTLS          bool
	VlessFlow          string
	VlessDecryption    string
	XHTTPMode          string
	CypherMethod       string
	ServerKey          string
	ServiceName        string
	Header             jsontext.Value
	Headers            map[string]string
	EnableREALITY      bool
	REALITYConfig      *REALITYConfig
	Hysteria2          *Hysteria2Config
	AnyTLS             *AnyTLSConfig
}

type AnyTLSConfig struct {
	PaddingScheme []string `json:"padding_scheme,omitempty"`
}

type Hysteria2Config struct {
	UDPIdleTimeout int64
	Congestion     string
	Salamander     string
}

type UserInfo struct {
	UID         int
	Email       string
	UUID        string
	Passwd      string
	SpeedLimit  uint64 // Bps
	DeviceLimit int
}

type OnlineUser struct {
	UID int
	IP  string
}

type UserTraffic struct {
	UID      int   `json:"user_id"`
	Upload   int64 `json:"u"`
	Download int64 `json:"d"`
}

type ClientInfo struct {
	APIHost  string
	NodeID   int
	NodeType string
}

type DetectRule struct {
	ID      int
	Pattern *regexp.Regexp
	Matcher *audit.Matcher
	Action  string
}

type DetectResult struct {
	MatchReason string `json:",omitempty"`
	UID         int
	RuleID      int
	EventID     string
	Destination string
	Action      string
	Count       int64
	FirstSeen   int64
	LastSeen    int64
}

type REALITYConfig struct {
	Dest             string
	ProxyProtocolVer uint64
	ServerNames      []string
	PrivateKey       string
	MinClientVer     string
	MaxClientVer     string
	MaxTimeDiff      uint64
	ShortIds         []string
}
