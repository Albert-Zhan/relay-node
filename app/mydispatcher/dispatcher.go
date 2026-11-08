// Package mydispatcher Package dispatcher implement the rate limiter and the online device counter
package mydispatcher

import "github.com/xtls/xray-core/features/outbound"

//go:generate go run github.com/xtls/xray-core/common/errors/errorgen

// Type identifies the outbound manager that applies RelayNode's user policies.
func Type() interface{} {
	return outbound.ManagerType()
}
