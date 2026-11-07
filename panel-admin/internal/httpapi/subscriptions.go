package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type subscriptionRequest struct {
	Format string    `json:"format"`
	IP     string    `json:"ip"`
	Status int       `json:"status"`
	At     time.Time `json:"at"`
}

func (s *Server) subscriptionInfo(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var user store.User
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		fail(c, err)
		return
	}
	view := gin.H{"initialized": false, "enabled": false, "urls": gin.H{}, "access_state": user.AccessState(time.Now()), "recent_requests": []subscriptionRequest{}}
	var sub store.UserSubscription
	err := s.Store.DB.WithContext(c.Request.Context()).First(&sub, "user_id = ?", id).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, err)
		return
	}
	if err == nil {
		token, err := s.Store.SubscriptionToken(sub)
		if err != nil {
			fail(c, err)
			return
		}
		base := s.Config.PublicURL + "/sub/" + token
		view["initialized"], view["enabled"], view["updated_at"] = true, sub.Enabled, sub.UpdatedAt
		view["urls"] = gin.H{"base64": base, "links": base + "/links", "xray": base + "/xray"}
	}
	nodes, _, err := s.clientNodes(c.Request.Context(), user, time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	unsupported := []gin.H{}
	for _, entry := range nodes {
		if err := protocol.LinkSupport(entry.node.Protocol, entry.settings); err != nil {
			unsupported = append(unsupported, gin.H{"node_id": entry.node.ID, "name": entry.node.Name, "reason": err.Error()})
		}
	}
	view["eligible_nodes"], view["unsupported_links"] = len(nodes), unsupported
	// Logs are bounded operational history in Redis, never the source of authorization.
	if s.Redis != nil {
		rows, err := s.Redis.LRange(c.Request.Context(), s.key(fmt.Sprintf("subscription-log:%d", id)), 0, 9).Result()
		if err != nil {
			view["logs_unavailable"] = true
		} else {
			logs := make([]subscriptionRequest, 0, len(rows))
			for _, row := range rows {
				var item subscriptionRequest
				if json.Unmarshal([]byte(row), &item) == nil {
					logs = append(logs, item)
				}
			}
			view["recent_requests"] = logs
		}
	}
	writeJSON(c, 200, view)
}
func (s *Server) changeSubscription(c *gin.Context, action string) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	enabled := false
	if action == "status" {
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
		enabled = *body.Enabled
	}
	if err := s.Store.ChangeSubscription(c.Request.Context(), id, adminFrom(c).ID, c.ClientIP(), action, enabled); err != nil {
		fail(c, err)
		return
	}
	s.subscriptionInfo(c)
}

var subscriptionLimiter = redis.NewScript(`local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],60) end; return n`)

func (s *Server) subscriptionLimit(c *gin.Context, scope string, limit int64) bool {
	n, err := subscriptionLimiter.Run(c.Request.Context(), s.Redis, []string{s.key("subscription-limit:" + scope)}).Int64()
	if err != nil {
		writeJSON(c, 503, gin.H{"error": "订阅服务暂时不可用"})
		return false
	}
	if n > limit {
		c.Header("Retry-After", "60")
		writeJSON(c, 429, gin.H{"error": "订阅请求过于频繁，请稍后重试"})
		return false
	}
	return true
}
func validSubscriptionToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	for _, ch := range token {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
			return false
		}
	}
	return true
}
func (s *Server) logSubscription(c *gin.Context, id uint64, format string) {
	data, err := json.Marshal(subscriptionRequest{Format: format, IP: c.ClientIP(), Status: c.Writer.Status(), At: time.Now().UTC()})
	if err != nil {
		return
	}
	key := s.key(fmt.Sprintf("subscription-log:%d", id))
	pipe := s.Redis.TxPipeline()
	pipe.LPush(c.Request.Context(), key, string(data))
	pipe.LTrim(c.Request.Context(), key, 0, 99)
	pipe.Expire(c.Request.Context(), key, 7*24*time.Hour)
	_, _ = pipe.Exec(c.Request.Context())
}

func subscriptionUserinfo(user store.User) string {
	value := fmt.Sprintf("upload=%d; download=%d; total=%d", user.Upload, user.Download, user.Quota)
	if user.ExpiresAt != nil {
		value += fmt.Sprintf("; expire=%d", user.ExpiresAt.Unix())
	}
	return value
}

func (s *Server) subscription(c *gin.Context) {
	if !s.subscriptionLimit(c, "ip:"+secret.Hash(c.ClientIP()), 120) {
		return
	}
	format := c.Param("format")
	if format == "" {
		format = "base64"
	}
	if format != "links" && format != "base64" && format != "xray" {
		bad(c, "订阅格式支持 links、base64、xray")
		return
	}
	token := c.Param("token")
	if !validSubscriptionToken(token) {
		writeJSON(c, 404, gin.H{"error": "订阅不存在或已禁用"})
		return
	}
	hash := secret.Hash(token)
	if !s.subscriptionLimit(c, "token:"+hash, 60) {
		return
	}
	var sub store.UserSubscription
	err := s.Store.DB.WithContext(c.Request.Context()).First(&sub, "token_hash = ?", hash).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(c, 404, gin.H{"error": "订阅不存在或已禁用"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	defer s.logSubscription(c, sub.UserID, format)
	if !sub.Enabled {
		writeJSON(c, 404, gin.H{"error": "订阅不存在或已禁用"})
		return
	}
	var user store.User
	if err = s.Store.DB.WithContext(c.Request.Context()).First(&user, sub.UserID).Error; err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	info := subscriptionUserinfo(user)
	c.Header("Subscription-Userinfo", info)
	if user.AccessState(now) != store.AccessAvailable {
		writeJSON(c, 403, gin.H{"error": "用户已停用、到期或配额用尽", "access_state": user.AccessState(now)})
		return
	}
	nodes, credentials, err := s.clientNodes(c.Request.Context(), user, now)
	if err != nil {
		fail(c, err)
		return
	}
	var body []byte
	contentType := "text/plain; charset=utf-8"
	filename := "panel-subscription.txt"
	if format == "xray" {
		profiles := make([]map[string]any, 0, len(nodes))
		for _, entry := range nodes {
			n := entry.node
			profiles = append(profiles, protocol.ClientProfile(n.Protocol, n.Address, n.Name, entry.settings, credentials))
		}
		body, err = json.Marshal(profiles, json.Deterministic(true))
		if err != nil {
			fail(c, err)
			return
		}
		contentType = "application/json; charset=utf-8"
		filename = "panel-subscription.json"
	} else {
		links := make([]string, 0, len(nodes))
		unsupported := []gin.H{}
		for _, entry := range nodes {
			n := entry.node
			link, err := protocol.ShareLink(n.Protocol, n.Address, n.Name, entry.settings, credentials)
			if err != nil {
				unsupported = append(unsupported, gin.H{"node_id": n.ID, "name": n.Name, "reason": err.Error()})
				continue
			}
			links = append(links, link)
		}
		if len(unsupported) > 0 {
			writeJSON(c, 422, gin.H{"error": "部分节点无法完整输出分享链接，请使用 Xray JSON 订阅", "unsupported_nodes": unsupported})
			return
		}
		text := strings.Join(links, "\n")
		if len(links) > 0 {
			text += "\n"
		}
		if format == "base64" {
			text = base64.StdEncoding.EncodeToString([]byte(text))
		}
		body = []byte(text)
	}
	// Revalidate authorization and current policy on every request, before 304.
	// Public proxies must not cache a credential-bearing response.
	c.Header("Cache-Control", "private, no-cache, max-age=0, must-revalidate")
	c.Header("Profile-Update-Interval", "6")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`"`)
	sum := sha256.Sum256(append(append([]byte(info), 0), body...))
	tag := `"` + hex.EncodeToString(sum[:]) + `"`
	c.Header("ETag", tag)
	if c.GetHeader("If-None-Match") == tag {
		c.Status(http.StatusNotModified)
		return
	}
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Type", contentType)
		c.Status(200)
		return
	}
	c.Data(200, contentType, body)
}
