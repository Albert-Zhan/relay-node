package api

import "errors"

// ConnectionLimits applies to logical dispatches, including multiplexed
// streams and UDP associations. Zero leaves the corresponding dimension open.
type ConnectionLimits struct {
	MaxBandwidthMbps   int `json:"max_bandwidth_mbps"`
	MaxConnections     int `json:"max_connections"`
	MaxNodeConnections int `json:"max_node_connections"`
	MaxUserConnections int `json:"max_user_connections"`
	MaxUserRate        int `json:"max_user_rate"`
	MaxUDPSessions     int `json:"max_udp_sessions"`
}

func (l ConnectionLimits) Validate() error {
	for _, v := range []int{l.MaxBandwidthMbps, l.MaxConnections, l.MaxNodeConnections, l.MaxUserConnections, l.MaxUserRate, l.MaxUDPSessions} {
		if v < 0 || v > 10000000 {
			return errors.New("connection limits must be between 0 and 10000000")
		}
	}
	return nil
}
