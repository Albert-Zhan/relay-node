package controller

import (
	"fmt"
	"strings"

	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/uuid"
	"github.com/xtls/xray-core/infra/conf"
	"github.com/xtls/xray-core/proxy/hysteria/account"
	"github.com/xtls/xray-core/proxy/shadowsocks_2022"
	"github.com/xtls/xray-core/proxy/trojan"
	"github.com/xtls/xray-core/proxy/vless"

	"github.com/Albert-Zhan/relay-node/api"
)

func (c *Controller) buildVmessUser(userInfo *[]api.UserInfo) (users []*protocol.User) {
	users = make([]*protocol.User, len(*userInfo))
	for i, user := range *userInfo {
		vmessAccount := &conf.VMessAccount{
			ID:       user.UUID,
			Security: "auto",
		}
		users[i] = &protocol.User{
			Level:   0,
			Email:   c.buildUserTag(&user), // Email: InboundTag|email|uid
			Account: serial.ToTypedMessage(vmessAccount.Build()),
		}
	}
	return users
}

func (c *Controller) buildVlessUser(userInfo *[]api.UserInfo) (users []*protocol.User) {
	users = make([]*protocol.User, len(*userInfo))
	for i, user := range *userInfo {
		vlessAccount := &vless.Account{
			Id:   user.UUID,
			Flow: c.nodeInfo.VlessFlow,
		}
		users[i] = &protocol.User{
			Level:   0,
			Email:   c.buildUserTag(&user),
			Account: serial.ToTypedMessage(vlessAccount),
		}
	}
	return users
}

func (c *Controller) buildTrojanUser(userInfo *[]api.UserInfo) (users []*protocol.User) {
	users = make([]*protocol.User, len(*userInfo))
	for i, user := range *userInfo {
		trojanAccount := &trojan.Account{
			Password: user.UUID,
		}
		users[i] = &protocol.User{
			Level:   0,
			Email:   c.buildUserTag(&user),
			Account: serial.ToTypedMessage(trojanAccount),
		}
	}
	return users
}

func (c *Controller) buildSSUser(userInfo *[]api.UserInfo) []*protocol.User {
	users := make([]*protocol.User, len(*userInfo))
	for i, user := range *userInfo {
		users[i] = &protocol.User{Level: 0, Email: c.buildUserTag(&user),
			Account: serial.ToTypedMessage(&shadowsocks_2022.Account{Key: user.Passwd})}
	}
	return users
}

func (c *Controller) buildHysteria2Users(userInfo []api.UserInfo) ([]*protocol.User, error) {
	users := make([]*protocol.User, len(userInfo))
	seen := make(map[uuid.UUID]struct{}, len(userInfo))
	for i, user := range userInfo {
		id, err := uuid.ParseString(user.UUID)
		if err != nil || id == (uuid.UUID{}) || !strings.EqualFold(id.String(), user.UUID) {
			return nil, fmt.Errorf("invalid Hysteria2 UUID for user %d", user.UID)
		}
		// The core ignores the two route bytes when matching UUID credentials.
		id[6], id[7] = 0, 0
		if _, duplicate := seen[id]; duplicate {
			return nil, fmt.Errorf("duplicate Hysteria2 credential for user %d", user.UID)
		}
		seen[id] = struct{}{}
		users[i] = &protocol.User{Email: c.buildUserTag(&user),
			Account: serial.ToTypedMessage(&account.Account{Auth: user.UUID})}
	}
	return users, nil
}

func (c *Controller) buildUserTag(user *api.UserInfo) string {
	return api.UserTag(c.Tag, *user)
}
