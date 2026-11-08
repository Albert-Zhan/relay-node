package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func (s *Server) registerNodeAPI() {
	nodes := s.Router.Group("/mod_mu", s.nodeAuth)
	nodes.GET("/nodes/:id/info", s.nodeInfo)
	nodes.GET("/users", s.nodeUsers)
	nodes.GET("/func/detect_rules", s.nodeDetectionRules)
	nodes.POST("/users/traffic", s.nodeTraffic)
	nodes.POST("/users/aliveip", s.nodeOnline)
	nodes.POST("/users/detectlog", s.nodeDetectionLogs)
}
func nodeOK(c *gin.Context, data any) { writeJSON(c, 200, gin.H{"ret": 1, "data": data}) }
func nodeError(c *gin.Context, status int, message string) {
	abortJSON(c, status, gin.H{"ret": 0, "msg": message})
}
func nodeFrom(c *gin.Context) store.Node { return c.MustGet("node").(store.Node) }
func (s *Server) nodeAuth(c *gin.Context) {
	keys := c.Request.URL.Query()["key"]
	if len(keys) != 1 || len(keys[0]) != 64 {
		nodeError(c, 401, "Invalid request.")
		return
	}
	if !s.authenticateNode(c, keys[0]) {
		return
	}
	c.Next()
}
func (s *Server) authenticateNode(c *gin.Context, key string) bool {
	var node store.Node
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("api_key_hash = ?", secret.Hash(key)).First(&node).Error; err != nil {
		nodeError(c, 401, "Invalid request.")
		return false
	}
	var allowed []string
	if json.Unmarshal([]byte(node.AllowedIPs), &allowed) != nil {
		nodeError(c, 503, "Service unavailable.")
		return false
	}
	if len(allowed) > 0 {
		ip, err := netip.ParseAddr(c.ClientIP())
		accepted := false
		if err == nil {
			ip = ip.Unmap()
			for _, raw := range allowed {
				if prefix, err := netip.ParsePrefix(raw); err == nil {
					accepted = accepted || prefix.Contains(ip)
				} else if address, err := netip.ParseAddr(raw); err == nil {
					accepted = accepted || address.Unmap() == ip
				}
			}
		}
		if !accepted {
			nodeError(c, 401, "Invalid request IP.")
			return false
		}
	}
	c.Set("node", node)
	return true
}
func (s *Server) matchNode(c *gin.Context) bool {
	node := nodeFrom(c)
	id, err := strconv.ParseUint(c.Query("node_id"), 10, 64)
	if err != nil || id != node.ID {
		nodeError(c, 403, "Invalid node.")
		return false
	}
	return true
}
func activeNode(c *gin.Context, node store.Node) bool {
	switch node.AccessState() {
	case store.AccessDeleted:
		nodeError(c, 200, "Node not found.")
	case store.AccessDisabled:
		nodeError(c, 200, "Node is not enabled.")
	case store.AccessQuotaExhausted:
		nodeError(c, 200, "Node out of bandwidth.")
	default:
		return true
	}
	return false
}

func etag(c *gin.Context, data any) {
	raw, err := json.Marshal(data, json.Deterministic(true))
	if err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	sum := sha256.Sum256(raw)
	tag := "\"" + hex.EncodeToString(sum[:]) + "\""
	c.Header("ETag", tag)
	if c.GetHeader("If-None-Match") == tag {
		c.Status(304)
		return
	}
	nodeOK(c, data)
}

func (s *Server) nodeInfo(c *gin.Context) {
	node := nodeFrom(c)
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id != node.ID {
		nodeError(c, 403, "Invalid node.")
		return
	}
	if !activeNode(c, node) {
		return
	}
	view, err := s.nodeConfigView(c.Request.Context(), node)
	if err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	data, _, err := s.nodeRuntimeData(c.Request.Context(), node, view)
	if err != nil {
		nodeError(c, 503, "Node configuration unavailable.")
		return
	}
	etag(c, data)
}
func (s *Server) nodeUsers(c *gin.Context) {
	if !s.matchNode(c) {
		return
	}
	node := nodeFrom(c)
	if !activeNode(c, node) {
		return
	}
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Node{}).Where("id = ?", node.ID).Updates(map[string]any{"last_seen_at": time.Now().UTC(), "last_seen_ip": c.ClientIP()}).Error; err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	view, err := s.nodeConfigView(c.Request.Context(), node)
	if err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	rows, err := s.nodeUserRows(c.Request.Context(), node, view.Settings)
	if err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	etag(c, rows)
}

// The exact authorized wire rows define the revision; counts or user timestamps
// alone cannot detect credential rotation or changed eligibility.
func (s *Server) nodeUserRows(ctx context.Context, node store.Node, settings protocol.Settings) ([]map[string]any, error) {
	rows := make([]map[string]any, 0)
	if node.AccessState() != store.AccessAvailable {
		return rows, nil
	}
	users, err := s.Store.EligibleUsers(ctx, node.ID)
	if err != nil {
		return nil, err
	}
	for _, user := range users {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := s.Store.Box.Open(user.CredentialsCipher, "user.credentials.v1")
		if err != nil {
			return nil, err
		}
		var credentials protocol.Credentials
		if err = json.Unmarshal(data, &credentials); err != nil {
			return nil, err
		}
		row := map[string]any{"id": user.ID, "node_speedlimit": user.SpeedLimit, "node_iplimit": user.IPLimit}
		if node.Protocol == "ss2022" {
			row["passwd"] = protocol.SS2022UserKey(credentials.Password, settings.Method)
		} else {
			row["uuid"] = credentials.UUID
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (s *Server) nodeTraffic(c *gin.Context) {
	if !s.matchNode(c) {
		return
	}
	var body struct {
		Data []store.Traffic `json:"data"`
	}
	if !bind(c, &body) {
		return
	}
	if body.Data == nil {
		nodeError(c, 400, "Invalid data.")
		return
	}
	if err := s.Store.ApplyTraffic(c.Request.Context(), nodeFrom(c).ID, body.Data); err != nil {
		nodeError(c, 400, "Traffic report rejected.")
		return
	}
	nodeOK(c, nil)
}

type onlineRow struct {
	NodeID     uint64    `json:"node_id"`
	UserID     uint64    `json:"user_id"`
	IP         string    `json:"ip"`
	LastSeenAt time.Time `json:"last_seen_at"`
}

func (s *Server) nodeOnline(c *gin.Context) {
	if !s.matchNode(c) {
		return
	}
	var body struct {
		Data []struct {
			UserID uint64 `json:"user_id"`
			IP     string `json:"ip"`
		} `json:"data"`
	}
	if !bind(c, &body) {
		return
	}
	if body.Data == nil || len(body.Data) > 5000 {
		nodeError(c, 400, "Invalid data.")
		return
	}
	node := nodeFrom(c)
	var bindings []store.NodeUser
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("node_id = ?", node.ID).Find(&bindings).Error; err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	known := map[uint64]bool{}
	for _, binding := range bindings {
		known[binding.UserID] = true
	}
	byUser := map[uint64][]redis.Z{}
	values := make([]redis.Z, 0, len(body.Data))
	now := time.Now().Unix()
	for _, row := range body.Data {
		ip, err := netip.ParseAddr(row.IP)
		if err != nil || ip.Zone() != "" || !known[row.UserID] {
			nodeError(c, 400, "Invalid online record.")
			return
		}
		value := redis.Z{Score: float64(now), Member: fmt.Sprintf("%d/%d/%s", node.ID, row.UserID, ip.Unmap())}
		values = append(values, value)
		byUser[row.UserID] = append(byUser[row.UserID], value)
	}
	_, err := s.Redis.TxPipelined(c.Request.Context(), func(pipe redis.Pipeliner) error {
		if len(values) > 0 {
			pipe.ZAdd(c.Request.Context(), s.key("online"), values...)
		}
		pipe.ZRemRangeByScore(c.Request.Context(), s.key("online"), "-inf", strconv.FormatInt(now-180, 10))
		pipe.Expire(c.Request.Context(), s.key("online"), 10*time.Minute)
		for user, records := range byUser {
			key := s.key(fmt.Sprintf("online-user:%d", user))
			pipe.ZAdd(c.Request.Context(), key, records...)
			pipe.ZRemRangeByScore(c.Request.Context(), key, "-inf", strconv.FormatInt(now-180, 10))
			pipe.Expire(c.Request.Context(), key, 10*time.Minute)
		}
		return nil
	})
	if err != nil {
		nodeError(c, 503, "Service unavailable.")
		return
	}
	nodeOK(c, nil)
}
func (s *Server) readOnline(c *gin.Context) ([]onlineRow, error) {
	key := s.key("online")
	now := time.Now().Unix()
	if err := s.Redis.ZRemRangeByScore(c.Request.Context(), key, "-inf", strconv.FormatInt(now-180, 10)).Err(); err != nil {
		return nil, err
	}
	values, err := s.Redis.ZRangeWithScores(c.Request.Context(), key, 0, -1).Result()
	if err != nil {
		return nil, err
	}
	rows := make([]onlineRow, 0, len(values))
	for _, value := range values {
		parts := strings.SplitN(fmt.Sprint(value.Member), "/", 3)
		if len(parts) != 3 {
			continue
		}
		node, _ := strconv.ParseUint(parts[0], 10, 64)
		user, _ := strconv.ParseUint(parts[1], 10, 64)
		rows = append(rows, onlineRow{NodeID: node, UserID: user, IP: parts[2], LastSeenAt: time.Unix(int64(value.Score), 0).UTC()})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].LastSeenAt.After(rows[j].LastSeenAt) })
	return rows, nil
}
func (s *Server) online(c *gin.Context) {
	rows, err := s.readOnline(c)
	if err != nil {
		fail(c, err)
		return
	}
	filtered := make([]onlineRow, 0, len(rows))
	for _, row := range rows {
		if id := c.Query("node_id"); id != "" && id != fmt.Sprint(row.NodeID) {
			continue
		}
		if id := c.Query("user_id"); id != "" && id != fmt.Sprint(row.UserID) {
			continue
		}
		filtered = append(filtered, row)
	}
	page, size := pagination(c)
	start := (page - 1) * size
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + size
	if end > len(filtered) {
		end = len(filtered)
	}
	writeJSON(c, 200, gin.H{"items": filtered[start:end], "total": len(filtered), "page": page, "page_size": size, "window_seconds": 180})
}
