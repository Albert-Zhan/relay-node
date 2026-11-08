package httpapi

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/skip2/go-qrcode"
	"gorm.io/gorm"
)

func (s *Server) portalStatus(c *gin.Context) {
	now := time.Now().UTC()
	user := portalUser(c)
	db := s.Store.DB.WithContext(c.Request.Context())
	nodes := []store.Node{}
	if err := db.Model(&store.Node{}).Select("nodes.id,nodes.name,nodes.protocol,nodes.enabled,nodes.traffic_limit,nodes.upload,nodes.download,nodes.last_seen_at").Joins("JOIN node_users ON node_users.node_id = nodes.id").Where("node_users.user_id = ? AND node_users.enabled = ? AND nodes.deleted_at IS NULL", user.ID, true).Order("nodes.id ASC").Find(&nodes).Error; err != nil {
		fail(c, err)
		return
	}
	ids := []uint64{0}
	known := map[uint64]string{}
	for _, n := range nodes {
		ids = append(ids, n.ID)
		known[n.ID] = n.Name
	}
	runtimes := []store.NodeRuntime{}
	if err := db.Select("node_id,last_seen_at,state,listener_ready,report_interval").Where("node_id IN ?", ids).Find(&runtimes).Error; err != nil {
		fail(c, err)
		return
	}
	runtimeMap := map[uint64]store.NodeRuntime{}
	for _, r := range runtimes {
		runtimeMap[r.NodeID] = r
	}
	notices := []store.MaintenanceNotice{}
	if err := db.Where("enabled = ? AND node_id IN ? AND starts_at <= ? AND (ends_at IS NULL OR ends_at > ?)", true, ids, now.Add(7*24*time.Hour), now).Order("starts_at ASC,id ASC").Limit(100).Find(&notices).Error; err != nil {
		fail(c, err)
		return
	}
	items := []gin.H{}
	for _, n := range nodes {
		r, exists := runtimeMap[n.ID]
		state := "unknown"
		var at *time.Time
		if exists {
			at = &r.LastSeenAt
			state = "stale"
			if runtimeFresh(&r) {
				state = "unavailable"
				if listenerOnline(&r) {
					state = "online"
					if r.State == "degraded" {
						state = "degraded"
					}
				}
			}
		}
		if n.AccessState() != store.AccessAvailable {
			state = "disabled"
		}
		maintenance := false
		for _, m := range notices {
			if (m.NodeID == 0 || m.NodeID == n.ID) && !m.StartsAt.After(now) {
				maintenance = true
			}
		}
		items = append(items, gin.H{"id": n.ID, "name": n.Name, "protocol": n.Protocol, "state": state, "last_report_at": at, "last_sync_at": n.LastSeenAt, "maintenance": maintenance})
	}
	key := s.key(fmt.Sprintf("online-user:%d", user.ID))
	online := []gin.H{}
	unavailable := false
	values, err := s.Redis.ZRevRangeByScoreWithScores(c.Request.Context(), key, &redis.ZRangeBy{Min: "(" + strconv.FormatInt(now.Unix()-180, 10), Max: "+inf", Offset: 0, Count: 501}).Result()
	if err != nil {
		unavailable = true
	} else {
		for _, v := range values {
			parts := strings.SplitN(fmt.Sprint(v.Member), "/", 3)
			if len(parts) != 3 {
				continue
			}
			id, _ := strconv.ParseUint(parts[0], 10, 64)
			owner, _ := strconv.ParseUint(parts[1], 10, 64)
			if owner != user.ID || known[id] == "" {
				continue
			}
			online = append(online, gin.H{"node_id": id, "node_name": known[id], "ip": parts[2], "last_seen_at": time.Unix(int64(v.Score), 0).UTC()})
			if len(online) == 500 {
				break
			}
		}
	}
	writeJSON(c, 200, gin.H{"now": now, "access_state": user.AccessState(now), "nodes": items, "maintenance": notices, "online": online, "online_unavailable": unavailable, "online_truncated": len(values) > 500, "window_seconds": 180})
}
func (s *Server) portalUsage(c *gin.Context) {
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start, err := time.Parse(time.DateOnly, c.DefaultQuery("from", today.AddDate(0, 0, -29).Format(time.DateOnly)))
	if err != nil {
		bad(c, "开始日期格式应为 YYYY-MM-DD")
		return
	}
	end, err := time.Parse(time.DateOnly, c.DefaultQuery("to", today.Format(time.DateOnly)))
	if err != nil || start.After(end) || end.After(today) || end.Sub(start) > 92*24*time.Hour {
		bad(c, "日期范围须为过去连续 1–93 天，按 UTC 统计")
		return
	}
	var nodeID uint64
	if v := c.Query("node_id"); v != "" {
		nodeID, err = strconv.ParseUint(v, 10, 64)
		if err != nil || nodeID == 0 {
			bad(c, "无效节点编号")
			return
		}
	}
	user := portalUser(c)
	base := s.Store.DB.WithContext(c.Request.Context()).Model(&store.DailyUsage{}).Where("user_id = ? AND day >= ? AND day <= ?", user.ID, start.Format(time.DateOnly), end.Format(time.DateOnly))
	type nodeTotal struct {
		NodeID   uint64 `json:"id"`
		Name     string `json:"name"`
		Upload   int64  `json:"upload"`
		Download int64  `json:"download"`
	}
	nodes := []nodeTotal{}
	if err := base.Session(&gorm.Session{}).Select("node_id,SUM(upload) AS upload,SUM(download) AS download").Group("node_id").Order("node_id ASC").Limit(1000).Scan(&nodes).Error; err != nil {
		fail(c, err)
		return
	}
	ids := []uint64{}
	for _, n := range nodes {
		ids = append(ids, n.NodeID)
	}
	names := []store.Node{}
	if len(ids) > 0 {
		if err := s.Store.DB.WithContext(c.Request.Context()).Select("id,name").Where("id IN ?", ids).Find(&names).Error; err != nil {
			fail(c, err)
			return
		}
	}
	byID := map[uint64]string{}
	for _, n := range names {
		byID[n.ID] = n.Name
	}
	for i := range nodes {
		nodes[i].Name = byID[nodes[i].NodeID]
		if nodes[i].Name == "" {
			nodes[i].Name = fmt.Sprintf("历史节点 #%d", nodes[i].NodeID)
		}
	}
	assigned := []store.Node{}
	if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Node{}).Select("nodes.id,nodes.name").Joins("JOIN node_users ON node_users.node_id = nodes.id").Where("node_users.user_id = ? AND node_users.enabled = ? AND nodes.deleted_at IS NULL", user.ID, true).Order("nodes.id ASC").Limit(1000).Find(&assigned).Error; err != nil {
		fail(c, err)
		return
	}
	present := map[uint64]bool{}
	for _, n := range nodes {
		present[n.NodeID] = true
	}
	for _, n := range assigned {
		if !present[n.ID] {
			nodes = append(nodes, nodeTotal{NodeID: n.ID, Name: n.Name})
		}
	}
	if nodeID > 0 {
		base = base.Where("node_id = ?", nodeID)
	}
	type usageDay struct {
		BilledUpload    int64  `json:"billed_upload"`
		BilledDownload  int64  `json:"billed_download"`
		BillingComplete bool   `json:"billing_complete"`
		Day             string `json:"day"`
		Upload          int64  `json:"upload"`
		Download        int64  `json:"download"`
	}
	daily := []usageDay{}
	if err := base.Select("DATE_FORMAT(day, '%Y-%m-%d') AS day,SUM(upload) AS upload,SUM(download) AS download,SUM(billed_upload) billed_upload,SUM(billed_download) billed_download,MIN(billing_complete) billing_complete").Group("day").Order("day ASC").Scan(&daily).Error; err != nil {
		fail(c, err)
		return
	}
	var totalUp, totalDown, billedUp, billedDown int64
	for _, d := range daily {
		if d.Upload < 0 || d.Download < 0 || d.BilledUpload < 0 || d.BilledDownload < 0 || billedUp > math.MaxInt64-d.BilledUpload || billedDown > math.MaxInt64-d.BilledDownload || totalUp > math.MaxInt64-d.Upload || totalDown > math.MaxInt64-d.Download {
			bad(c, "用量总计超出范围，请缩小查询区间")
			return
		}
		totalUp += d.Upload
		totalDown += d.Download
		billedUp += d.BilledUpload
		billedDown += d.BilledDownload
	}
	writeJSON(c, 200, gin.H{"from": start.Format(time.DateOnly), "to": end.Format(time.DateOnly), "timezone": "UTC", "daily": daily, "nodes": nodes, "upload": totalUp, "download": totalDown, "period_billed_upload": billedUp, "period_billed_download": billedDown, "billed_upload": user.Upload, "billed_download": user.Download, "quota": user.Quota, "node_id": nodeID})
}
func (s *Server) portalSubscriptionQR(c *gin.Context) {
	format := c.DefaultQuery("format", "auto")
	if format != "auto" && !protocol.KnownFormat(format) {
		bad(c, "未知订阅格式")
		return
	}
	var sub store.UserSubscription
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&sub, "user_id = ? AND enabled = ?", portalUser(c).ID, true).Error; err != nil {
		fail(c, err)
		return
	}
	token, err := s.Store.SubscriptionToken(sub)
	if err != nil {
		fail(c, err)
		return
	}
	value := s.Config.PublicURL + "/sub/" + token
	if format != "auto" {
		value += "/" + format
	}
	if c.Query("info") == "0" {
		value += "?info=0"
	}
	s.qrImage(c, value)
}
func (s *Server) portalConnectionQR(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	nodes, credentials, err := s.clientNodes(c.Request.Context(), portalUser(c), time.Now())
	if err != nil {
		fail(c, err)
		return
	}
	for _, entry := range nodes {
		n := entry.node
		if n.ID == id {
			link, err := protocol.ShareLink(n.Protocol, n.Address, n.Name, entry.settings, credentials)
			if err != nil {
				bad(c, "此节点不能生成通用分享二维码，请导入订阅")
				return
			}
			s.qrImage(c, link)
			return
		}
	}
	c.Status(404)
}
func (s *Server) qrImage(c *gin.Context, value string) {
	png, err := qrcode.Encode(value, qrcode.Medium, 320)
	if err != nil {
		bad(c, "内容过长，无法生成二维码，请复制链接")
		return
	}
	c.Data(200, "image/png", png)
}
