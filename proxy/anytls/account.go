package anytls

import (
	"fmt"

	"github.com/xtls/xray-core/common/protocol"
	"google.golang.org/protobuf/proto"
)

type MemoryAccount struct {
	Password string
}

func (a *Account) AsAccount() (protocol.Account, error) {
	if a.Password == "" {
		return nil, fmt.Errorf("AnyTLS password cannot be empty")
	}
	return &MemoryAccount{Password: a.Password}, nil
}

func (a *MemoryAccount) Equals(other protocol.Account) bool {
	b, ok := other.(*MemoryAccount)
	return ok && a.Password == b.Password
}

func (a *MemoryAccount) ToProto() proto.Message {
	return &Account{Password: a.Password}
}
