package api

import "errors"

// ConnectionLimits applies to logical dispatches, including multiplexed
// streams and UDP associations. Zero leaves the corresponding dimension open.
type ConnectionLimits struct {
	MaxConnections     int `json:"max_connections" mapstructure:"MaxConnections"`
	MaxNodeConnections int `json:"max_node_connections" mapstructure:"MaxNodeConnections"`
	MaxUserConnections int `json:"max_user_connections" mapstructure:"MaxUserConnections"`
	MaxUserRate        int `json:"max_user_rate" mapstructure:"MaxUserRate"`
	MaxUDPSessions     int `json:"max_udp_sessions" mapstructure:"MaxUDPSessions"`
}

func (l ConnectionLimits) Validate() error {
	for _, v := range []int{l.MaxConnections, l.MaxNodeConnections, l.MaxUserConnections, l.MaxUserRate, l.MaxUDPSessions} {
		if v < 0 || v > 10000000 {
			return errors.New("connection limits must be between 0 and 10000000")
		}
	}
	return nil
}
