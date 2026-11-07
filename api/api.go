// Package api contains all the api used by XrayR
// To implement an api , one needs to implement the interface below.

package api

import "context"

// ContextClient lets controllers cancel in-flight requests on shutdown.
type ContextClient interface{ SetContext(context.Context) }

// CacheInvalidator retries fetched state when applying it to the core failed.
type CacheInvalidator interface{ InvalidateCache() }

// API is the interface for different panel's api.
type API interface {
	GetNodeInfo() (nodeInfo *NodeInfo, err error)
	GetUserList() (userList *[]UserInfo, err error)
	ReportNodeStatus(nodeStatus *NodeStatus) (err error)
	ReportNodeOnlineUsers(onlineUser *[]OnlineUser) (err error)
	ReportUserTraffic(userTraffic *[]UserTraffic) (err error)
	Describe() ClientInfo
	GetNodeRule() (ruleList *[]DetectRule, err error)
	ReportIllegal(detectResultList *[]DetectResult) (err error)
	Debug()
}
