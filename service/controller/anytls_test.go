package controller

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestAnyTLSValidateSnapshot(t *testing.T) {
	c := &Controller{Tag: "test"}
	for _, password := range []string{"", "private-password-123", "\xff"} {
		users := []api.UserInfo{{UID: 1, UUID: "private-password-123"}, {UID: 2, UUID: password}}
		if err := c.validateUsers(&users, &api.NodeInfo{NodeType: "AnyTLS"}); err == nil || strings.Contains(err.Error(), "private-password-123") {
			t.Fatal("invalid snapshot accepted or credential disclosed")
		}
	}
}

func BenchmarkAnyTLSValidateSnapshot(b *testing.B) {
	c := &Controller{Tag: "test"}
	node := &api.NodeInfo{NodeType: "AnyTLS"}
	users := make([]api.UserInfo, 10000)
	for i := range users {
		users[i] = api.UserInfo{UID: i + 1, UUID: fmt.Sprintf("11111111-1111-4111-8111-%012d", i)}
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := c.validateUsers(&users, node); err != nil {
			b.Fatal(err)
		}
	}
}
