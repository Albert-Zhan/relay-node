package controller

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/proxy"
)

func TestAccountValidationDoesNotLogCredentials(t *testing.T) {
	for _, kind := range []string{"Vless", "Vmess"} {
		t.Run(kind, func(t *testing.T) {
			c, _, _ := trafficController(t)
			secret := strings.Repeat("private-account-token-", 4)
			users := []api.UserInfo{{UID: 7, UUID: secret}}
			err := c.validateUsers(&users, &api.NodeInfo{NodeType: kind})
			if err == nil {
				t.Fatal("invalid account accepted")
			}
			var typed *AccountError
			if !errors.As(err, &typed) || typed.UID != 7 || typed.Operation != "validate" {
				t.Fatalf("missing diagnostic metadata: %T", err)
			}
			var output bytes.Buffer
			logger := log.New()
			logger.SetOutput(&output)
			logger.WithError(err).Warn("Periodic update failed; will retry")
			if strings.Contains(output.String(), secret) {
				t.Fatal("credential reached log output")
			}
			if errors.Unwrap(err) == nil {
				t.Fatal("core cause was discarded")
			}
		})
	}
}

type credentialFailure struct {
	proxy.Inbound
	proxy.UserManager
	cause error
}

func (m *credentialFailure) AddUser(context.Context, *protocol.MemoryUser) error { return m.cause }
func (m *credentialFailure) RemoveUser(context.Context, string) error            { return m.cause }

func TestAccountMutationErrorsRetainCauseWithoutPrintingIt(t *testing.T) {
	c, _ := recoveryController(t)
	secret := "user-credential-that-must-not-be-logged"
	cause := errors.New(secret)
	c.ibm = &recoveryInboundManager{h: &recoveryInbound{p: &credentialFailure{cause: cause}}}
	built, err := c.protocolUsers(c.userList, c.nodeInfo)
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{c.addUsers(built, c.Tag), c.removeUsers([]string{c.buildUserTag(&(*c.userList)[0])}, c.Tag)} {
		if err == nil || !errors.Is(err, cause) {
			t.Fatal("mutation cause was lost")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatal("mutation error printed credentials")
		}
	}
}
