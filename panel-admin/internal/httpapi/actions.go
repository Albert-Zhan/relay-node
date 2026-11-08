package httpapi

import (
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
	s.connectionsFor(c, user)
}
func (s *Server) connectionsFor(c *gin.Context, user store.User) {
	nodes, credentials, err := s.clientNodes(c.Request.Context(), user, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	items := []gin.H{}
	for _, entry := range nodes {
		node, settings := entry.node, entry.settings
		item := gin.H{"node_id": node.ID, "name": node.Name, "protocol": node.Protocol, "enabled": node.Enabled, "config": protocol.ClientConfig(node.Protocol, node.Address, settings, credentials)}
		link, err := protocol.ShareLink(node.Protocol, node.Address, node.Name, settings, credentials)
		if err != nil {
			item["share_error"] = err.Error()
		} else {
			item["share_link"] = link
		}
		items = append(items, item)
	}
	writeJSON(c, 200, gin.H{"items": items, "access_state": user.AccessState(time.Now())})
}
