// Package api defines the SSPanel data boundary and controller test contracts.

package api

import "context"

// ContextClient lets controllers cancel in-flight requests on shutdown.
type ContextClient interface{ SetContext(context.Context) }

// ContextView creates a request-scoped view without changing other workers.
type ContextView interface{ WithContext(context.Context) API }

// CacheInvalidator retries fetched state when applying it to the core failed.
type CacheInvalidator interface{ InvalidateCache() }

// API separates SSPanel requests from node lifecycle and accounting.
type API interface {
	GetNodeInfo() (nodeInfo *NodeInfo, err error)
	GetUserList() (userList *[]UserInfo, err error)
	ReportNodeOnlineUsers(onlineUser *[]OnlineUser) (err error)
	ReportUserTraffic(userTraffic *[]UserTraffic) (err error)
	Describe() ClientInfo
	GetNodeRule() (ruleList *[]DetectRule, err error)
	ReportIllegal(detectResultList *[]DetectResult) (err error)
	Debug()
}
