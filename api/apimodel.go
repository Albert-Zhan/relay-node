package api

import (
	"encoding/json/jsontext"
	"regexp"

	"github.com/XrayR-project/XrayR/common/audit"
)

const (
	UserNotModified = "users not modified"
	NodeNotModified = "node not modified"
	RuleNotModified = "rules not modified"
)

// Config API config
type Config struct {
	APIHost      string
	NodeID       int
	Key          string
	Timeout      int
	RuleListPath string
}

type NodeInfo struct {
	UsersStatusVersion  int
	AuditStatusVersion  int
	TrafficVersion      int
	TrafficTimeVersion  int
	StatusVersion       int
	ConfigRevision      string
	Certificate         *CertificateReference
	AcceptProxyProtocol bool
	DisableUDP          bool
	Authority           string
	NodeType            string // Normalized protocol discovered from the panel.
	NodeID              int
	Port                uint32
	SpeedLimit          uint64 // Bps
	AlterID             uint16
	TransportProtocol   string
	Host                string
	Path                string
	EnableTLS           bool
	EnableVless         bool
	VlessFlow           string
	VlessDecryption     string
	XHTTPMode           string
	CypherMethod        string
	ServerKey           string
	ServiceName         string
	Header              jsontext.Value
	Headers             map[string]string
	EnableREALITY       bool
	REALITYConfig       *REALITYConfig
}

type UserInfo struct {
	UID         int
	Email       string
	UUID        string
	Passwd      string
	Method      string
	SpeedLimit  uint64 // Bps
	DeviceLimit int
}

type OnlineUser struct {
	UID int
	IP  string
}

type UserTraffic struct {
	UID      int    `json:"user_id"`
	Email    string `json:"-"`
	Upload   int64  `json:"u"`
	Download int64  `json:"d"`
}

type ClientInfo struct {
	APIHost  string
	NodeID   int
	Key      string
	NodeType string
}

type DetectRule struct {
	ID      int
	Pattern *regexp.Regexp
	Matcher *audit.Matcher
	Action  string
}

type DetectResult struct {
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
