package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type subscriptionRequest struct {
	Client string    `json:"client,omitempty"`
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
	s.subscriptionInfoFor(c, user)
}
func (s *Server) subscriptionInfoFor(c *gin.Context, user store.User) {
	id := user.ID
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
		urls := gin.H{"auto": base}
		for _, item := range protocol.SubscriptionCatalog(nil) {
			urls[item.ID] = base + "/" + item.ID
		}
		view["urls"] = urls
	}
	nodes, credentials, err := s.clientNodes(c.Request.Context(), user, time.Now())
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
	data := subscriptionData(user, nodes, credentials, "")
	view["formats"] = protocol.SubscriptionCatalog(data.Nodes)
	view["info_names"] = data.InfoNames()
	history, _, historyErr := s.Store.SubscriptionHistory(c.Request.Context(), id, 1, 10)
	if historyErr == nil && len(history) > 0 {
		view["recent_requests"] = history
		view["history_source"] = "database"
	} else if historyErr != nil {
		view["logs_unavailable"] = true
	}
	if p, e := s.Store.ActivityPolicy(c.Request.Context()); e == nil {
		view["history_retention_days"] = p.SubscriptionRetentionDays
	}
	// Logs are bounded operational history in Redis, never the source of authorization.
	if len(history) == 0 && s.Redis != nil {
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
			if len(logs) > 0 {
				view["history_source"] = "redis_legacy"
			}
		}
	}
	writeJSON(c, 200, view)
}
func (s *Server) changeSubscription(c *gin.Context, action string) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	enabled, ok := subscriptionChangeInput(c, action)
	if !ok {
		return
	}

	if err := s.Store.ChangeSubscription(c.Request.Context(), id, adminFrom(c).ID, c.ClientIP(), action, enabled); err != nil {
		fail(c, err)
		return
	}
	s.subscriptionInfo(c)
}

func subscriptionChangeInput(c *gin.Context, action string) (bool, bool) {
	if action != "status" {
		return false, true
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !bind(c, &body) {
		return false, false
	}
	if body.Enabled == nil {
		bad(c, "缺少启用状态")
		return false, false
	}
	return *body.Enabled, true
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
	item := subscriptionRequest{Client: protocol.SubscriptionClient(c.GetHeader("User-Agent")), Format: format, IP: c.ClientIP(), Status: c.Writer.Status(), At: time.Now().UTC()}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
	defer cancel()
	if err := s.Store.DB.WithContext(ctx).Create(&store.SubscriptionAccess{UserID: id, Client: item.Client, Format: item.Format, IP: item.IP, Status: item.Status, CreatedAt: item.At}).Error; err != nil {
		log.Print("subscription request history persistence failed")
	}
	data, err := json.Marshal(item)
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
	return protocol.SubscriptionUserinfo(protocol.SubscriptionData{Upload: user.Upload, Download: user.Download, Quota: user.Quota, ExpiresAt: user.ExpiresAt})
}

func (s *Server) subscription(c *gin.Context) {
	if !s.subscriptionLimit(c, "ip:"+secret.Hash(c.ClientIP()), 120) {
		return
	}
	format := c.Param("format")
	if format == "" || format == "auto" {
		format = c.Query("format")
		if format == "" || format == "auto" {
			format = protocol.DetectSubscriptionFormat(c.GetHeader("User-Agent"))
			c.Header("Vary", "User-Agent")
		}
	}
	format = protocol.CanonicalFormat(format)
	if !protocol.KnownFormat(format) {
		bad(c, "未知订阅格式，请查看面板支持的订阅格式列表")
		return
	}
	infoNodes, strict := true, false
	for name, target := range map[string]*bool{"info": &infoNodes, "strict": &strict} {
		if value, exists := c.GetQuery(name); exists {
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				bad(c, "info / strict 参数必须为 0 或 1")
				return
			}
			*target = parsed
		}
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
	user, enabled, err := s.Store.SubscriptionUser(c.Request.Context(), hash)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(c, 404, gin.H{"error": "订阅不存在或已禁用"})
		return
	}
	if err != nil {
		fail(c, err)
		return
	}
	defer s.logSubscription(c, user.ID, format)
	if !enabled {
		writeJSON(c, 404, gin.H{"error": "订阅不存在或已禁用"})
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
	data := subscriptionData(user, nodes, credentials, s.Config.PublicURL+"/sub/"+token)
	output, err := protocol.RenderSubscription(format, data, infoNodes)
	if err != nil {
		fail(c, err)
		return
	}
	if strict && len(output.Excluded) > 0 {
		writeJSON(c, 422, gin.H{"error": "此格式无法完整输出部分节点，请选择兼容格式或关闭 strict 模式", "unsupported_nodes": output.Excluded})
		return
	}
	body := output.Body
	c.Header("X-Subscription-Node-Count", strconv.Itoa(output.NodeCount))
	c.Header("X-Subscription-Skipped-Nodes", strconv.Itoa(len(output.Excluded)))
	c.Header("X-Subscription-Info-Nodes", strconv.Itoa(output.InfoCount))
	c.Header("Profile-Web-Page-Url", s.Config.PublicURL)
	c.Header("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte("Panel Admin · "+user.Name)))

	// Revalidate authorization and current policy on every request, before 304.
	// Public proxies must not cache a credential-bearing response.
	c.Header("Cache-Control", "private, no-cache, max-age=0, must-revalidate")
	c.Header("Profile-Update-Interval", "6")
	c.Header("Content-Disposition", `attachment; filename="`+output.Filename+`"`)
	sum := sha256.Sum256(append(append([]byte(info), 0), body...))
	tag := `"` + hex.EncodeToString(sum[:]) + `"`
	c.Header("ETag", tag)
	if c.GetHeader("If-None-Match") == tag {
		c.Status(http.StatusNotModified)
		return
	}
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Type", output.ContentType)
		c.Status(200)
		return
	}
	c.Data(200, output.ContentType, body)
}
