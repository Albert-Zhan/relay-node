package sspanel

import "encoding/json/jsontext"

// NodeInfoResponse is the response of node
type NodeInfoResponse struct {
	Extensions      jsontext.Value `json:"extensions"`
	Group           int            `json:"node_group"`
	Class           int            `json:"node_class"`
	SpeedLimit      float64        `json:"node_speedlimit"`
	TrafficRate     float64        `json:"traffic_rate"`
	Sort            *int           `json:"sort"`
	RawServerString string         `json:"server"`
	Type            string         `json:"type"`
	CustomConfig    jsontext.Value `json:"custom_config"`
	Version         string         `json:"version"`
}

type CustomConfig struct {
	UDP             *bool             `json:"udp"`
	OffsetPortNode  string            `json:"offset_port_node"`
	Host            string            `json:"host"`
	Method          string            `json:"method"`
	ServerKey       string            `json:"server_key"`
	TLS             string            `json:"tls"`
	EnableVless     string            `json:"enable_vless"`
	Network         string            `json:"network"`
	Security        string            `json:"security"`
	Path            string            `json:"path"`
	VerifyCert      bool              `json:"verify_cert"`
	Obfs            string            `json:"obfs"`
	Header          jsontext.Value    `json:"header"`
	AllowInsecure   string            `json:"allow_insecure"`
	Servicename     string            `json:"servicename"`
	EnableXtls      string            `json:"enable_xtls"`
	Flow            string            `json:"flow"`
	VlessDecryption string            `json:"vless_decryption"`
	XHTTPOpts       *XHTTPOptions     `json:"xhttp-opts,omitempty"`
	EnableREALITY   bool              `json:"enable_reality"`
	RealityOpts     *REALITYConfig    `json:"reality-opts"`
	WSOpts          *WebSocketOptions `json:"ws-opts,omitempty"`
	GRPCOpts        *GRPCOptions      `json:"grpc-opts,omitempty"`
}

type WebSocketOptions struct {
	Path    *string           `json:"path"`
	Headers map[string]string `json:"headers"`
}

type GRPCOptions struct {
	ServiceName *string `json:"grpc-service-name"`
	Authority   string  `json:"authority"`
}

// UserResponse is the response of user
type UserResponse struct {
	ID          int     `json:"id"`
	Passwd      string  `json:"passwd"`
	Port        uint32  `json:"port"`
	Method      string  `json:"method"`
	SpeedLimit  float64 `json:"node_speedlimit"`
	DeviceLimit int     `json:"node_iplimit"`
	UUID        string  `json:"uuid"`
	AliveIP     int     `json:"alive_ip"`
}

// Response is the common response
type Response struct {
	Msg  string         `json:"msg"`
	Ret  uint           `json:"ret"`
	Data jsontext.Value `json:"data"`
}

// PostData is the data structure of post data
type PostData struct {
	Data interface{} `json:"data"`
}

// OnlineUser is the data structure of online user
type OnlineUser struct {
	UID int    `json:"user_id"`
	IP  string `json:"ip"`
}

// UserTraffic is the data structure of traffic
type UserTraffic struct {
	UID      int   `json:"user_id"`
	Upload   int64 `json:"u"`
	Download int64 `json:"d"`
}

type RuleItem struct {
	ID        int    `json:"id"`
	Content   string `json:"regex"`
	Type      *int   `json:"type"`
	MatchType string `json:"match_type"`
	Value     string `json:"value"`
	Action    string `json:"action"`
}

type IllegalItem struct {
	ID          int    `json:"list_id"`
	UID         int    `json:"user_id"`
	EventID     string `json:"event_id,omitempty"`
	Destination string `json:"destination,omitempty"`
	Action      string `json:"action,omitempty"`
	Count       int64  `json:"count,omitempty"`
	FirstSeen   int64  `json:"first_seen,omitempty"`
	LastSeen    int64  `json:"last_seen,omitempty"`
}

type REALITYConfig struct {
	Dest             string   `json:"dest,omitempty"`
	ProxyProtocolVer uint64   `json:"proxy_protocol_ver,omitempty"`
	ServerNames      []string `json:"server_names,omitempty"`
	PrivateKey       string   `json:"private_key,omitempty"`
	MinClientVer     string   `json:"min_client_ver,omitempty"`
	MaxClientVer     string   `json:"max_client_ver,omitempty"`
	MaxTimeDiff      uint64   `json:"max_time_diff,omitempty"`
	ShortIds         []string `json:"short_ids,omitempty"`
}

type XHTTPOptions struct {
	Mode string `json:"mode"`
}
