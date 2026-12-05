//go:build !with_anytls

package controller

import (
	"fmt"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf"
)

func anyTLSAvailable() error {
	return fmt.Errorf("AnyTLS support is not compiled in; rebuild with -tags with_anytls or BUILD_TAGS=with_anytls")
}

func buildAnyTLSInbound(*api.NodeInfo, *conf.InboundDetourConfig) (*core.InboundHandlerConfig, error) {
	return nil, anyTLSAvailable()
}

func (c *Controller) buildAnyTLSUsers([]api.UserInfo) ([]*protocol.User, error) {
	return nil, anyTLSAvailable()
}
