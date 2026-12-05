//go:build !with_anytls

package controller

import (
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestAnyTLSDisabledBuildGivesActionableError(t *testing.T) {
	_, err := InboundBuilder(&Config{}, &api.NodeInfo{NodeType: "AnyTLS", Port: 443}, "test")
	if err == nil || !strings.Contains(err.Error(), "with_anytls") {
		t.Fatalf("missing build guidance: %v", err)
	}
}
