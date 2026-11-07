package httpapi

import (
	"encoding/json/v2"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) nodeStatus(c *gin.Context) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &body) {
		return
	}
	if body.Enabled == nil {
		bad(c, "缺少启用状态")
		return
	}
	s.mutation(c, "node", "status", map[string]any{"enabled": *body.Enabled, "updated_at": time.Now().UTC()})
}
func (s *Server) userStatus(c *gin.Context) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &body) {
		return
	}
	if body.Enabled == nil {
		bad(c, "缺少启用状态")
		return
	}
	s.mutation(c, "user", "status", map[string]any{"enabled": *body.Enabled, "updated_at": time.Now().UTC()})
}

func (s *Server) userConnections(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var user store.User
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		fail(c, err)
		return
	}
	raw, err := s.Store.Box.Open(user.CredentialsCipher, "user.credentials.v1")
	if err != nil {
		fail(c, err)
		return
	}
	var credentials protocol.Credentials
	if err := json.Unmarshal(raw, &credentials); err != nil {
		fail(c, err)
		return
	}
	var nodes []store.Node
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Node{}).Select("nodes.*").Joins("JOIN node_users ON node_users.node_id = nodes.id").Where("node_users.user_id = ? AND node_users.enabled = ? AND nodes.deleted_at IS NULL", id, true).Order("nodes.id ASC").Find(&nodes).Error; err != nil {
		fail(c, err)
		return
	}
	items := []gin.H{}
	for _, node := range nodes {
		view, err := s.nodeView(node)
		if err != nil {
			fail(c, err)
			return
		}
		items = append(items, gin.H{"node_id": node.ID, "name": node.Name, "protocol": node.Protocol, "enabled": node.Enabled, "config": protocol.ClientConfig(node.Protocol, node.Address, view.Settings, credentials)})
	}
	writeJSON(c, 200, gin.H{"items": items})
}
