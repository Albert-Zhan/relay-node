package httpapi

import (
	"context"
	"encoding/json/v2"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

type clientNode struct {
	node     store.Node
	settings protocol.Settings
}

func (s *Server) clientNodes(ctx context.Context, user store.User, now time.Time) ([]clientNode, protocol.Credentials, error) {
	result := make([]clientNode, 0)
	nodes, err := s.Store.EligibleNodes(ctx, user, now)
	if err != nil || len(nodes) == 0 {
		return result, protocol.Credentials{}, err
	}
	var credentials protocol.Credentials
	data, err := s.Store.Box.Open(user.CredentialsCipher, "user.credentials.v1")
	if err != nil {
		return nil, credentials, err
	}
	if err = json.Unmarshal(data, &credentials); err != nil {
		return nil, credentials, err
	}
	for _, node := range nodes {
		data, err := s.Store.Box.Open(node.SettingsCipher, "node.settings.v1")
		if err != nil {
			return nil, credentials, err
		}
		var settings protocol.Settings
		if err = json.Unmarshal(data, &settings); err != nil {
			return nil, credentials, err
		}
		result = append(result, clientNode{node: node, settings: settings})
	}
	return result, credentials, nil
}

func subscriptionData(user store.User, nodes []clientNode, credentials protocol.Credentials, base string) protocol.SubscriptionData {
	data := protocol.SubscriptionData{Name: user.Name, BaseURL: base, Upload: user.Upload, Download: user.Download, Quota: user.Quota, ExpiresAt: user.ExpiresAt, Credentials: credentials, Nodes: make([]protocol.SubscriptionNode, 0, len(nodes))}
	for _, entry := range nodes {
		n := entry.node
		data.Nodes = append(data.Nodes, protocol.SubscriptionNode{ID: n.ID, Name: n.Name, Kind: n.Protocol, Address: n.Address, Settings: entry.settings})
	}
	return data
}
