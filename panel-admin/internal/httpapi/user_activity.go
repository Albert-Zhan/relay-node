package httpapi

import (
	"encoding/json/v2"
	"strconv"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (s *Server) registerUserActivityAPI(admin, user *gin.RouterGroup) {
	user.GET("/audit/rules", s.userAuditRules)
	user.GET("/audit/logs", s.userAuditLogs)
	user.GET("/subscription/history", func(c *gin.Context) { s.subscriptionHistory(c, portalUser(c).ID) })
	admin.GET("/users/:id/subscription/history", func(c *gin.Context) {
		if id, ok := idFrom(c); ok {
			s.subscriptionHistory(c, id)
		}
	})
	admin.GET("/activity/settings", func(c *gin.Context) {
		p, err := s.Store.ActivityPolicy(c.Request.Context())
		if err != nil {
			fail(c, err)
			return
		}
		writeJSON(c, 200, p)
	})
	admin.PUT("/activity/settings", func(c *gin.Context) {
		var p store.ActivitySettings
		if !bind(c, &p) {
			return
		}
		if err := s.Store.SaveActivityPolicy(c.Request.Context(), p, adminFrom(c).ID, c.ClientIP()); err != nil {
			commerceFail(c, err)
			return
		}
		writeJSON(c, 200, gin.H{"ok": true})
	})
	admin.GET("/nodes/:id/billing-policy", func(c *gin.Context) { s.billingPolicy(c, false) })
	admin.PUT("/nodes/:id/billing-policy", s.saveBillingPolicy)
	admin.GET("/nodes/:id/billing-history", s.billingHistory)
	user.GET("/nodes/:id/billing-policy", func(c *gin.Context) { s.billingPolicy(c, true) })
}
func (s *Server) userAuditRules(c *gin.Context) {
	page, size := pagination(c)
	var total int64
	rows := []struct {
		ID        uint64 `json:"id"`
		Name      string `json:"name"`
		MatchType string `json:"match_type"`
		Value     string `json:"value"`
		Action    string `json:"action"`
		NodeID    uint64 `json:"node_id"`
	}{}
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.DetectionRule{}).Where("deleted_at IS NULL AND enabled=TRUE AND EXISTS(SELECT 1 FROM node_users b JOIN nodes n ON n.id=b.node_id WHERE b.user_id=? AND b.enabled=TRUE AND n.deleted_at IS NULL AND (detection_rules.node_id=0 OR detection_rules.node_id=b.node_id))", portalUser(c).ID)
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Select("id,name,match_type,value,action,node_id").Order("id DESC").Offset((page - 1) * size).Limit(size).Scan(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
func activityDateFilter(c *gin.Context, db *gorm.DB, column string) (*gorm.DB, bool) {
	for _, v := range []struct{ param, operator string }{{"from", ">="}, {"to", "<"}} {
		if raw := c.Query(v.param); raw != "" {
			t, err := time.Parse(time.DateOnly, raw)
			if err != nil {
				bad(c, "日期格式应为 YYYY-MM-DD（UTC）")
				return db, false
			}
			if v.param == "to" {
				t = t.AddDate(0, 0, 1)
			}
			db = db.Where(column+" "+v.operator+" ?", t)
		}
	}
	return db, true
}
func (s *Server) userAuditLogs(c *gin.Context) {
	page, size := pagination(c)
	rows := []struct {
		ID          uint64    `json:"id"`
		NodeID      uint64    `json:"node_id"`
		RuleName    string    `json:"rule_name"`
		Destination string    `json:"destination"`
		Action      string    `json:"action"`
		Count       int64     `json:"count"`
		FirstSeen   time.Time `json:"first_seen"`
		LastSeen    time.Time `json:"last_seen"`
	}{}
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.DetectionLog{}).Where("user_id=?", portalUser(c).ID)
	db, ok := activityDateFilter(c, db, "created_at")
	if !ok {
		return
	}
	if action := c.Query("action"); action != "" {
		if action != "block" && action != "log" {
			bad(c, "无效审计动作")
			return
		}
		db = db.Where("action=?", action)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Select("id,node_id,rule_name,destination,action,count,first_seen,last_seen").Order("id DESC").Offset((page - 1) * size).Limit(size).Scan(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	var retention store.DetectionRetention
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&retention, 1).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size, "retention_enabled": retention.Enabled, "retention_days": retention.KeepDays})
}
func (s *Server) subscriptionHistory(c *gin.Context, user uint64) {
	page, size := pagination(c)
	rows := []store.SubscriptionAccess{}
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.SubscriptionAccess{}).Where("user_id=?", user)
	db, ok := activityDateFilter(c, db, "created_at")
	if !ok {
		return
	}
	if status := c.Query("status"); status != "" {
		n, err := strconv.Atoi(status)
		if err != nil || n < 100 || n > 599 {
			bad(c, "无效 HTTP 状态码")
			return
		}
		db = db.Where("status=?", n)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Order("created_at DESC,id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	p, err := s.Store.ActivityPolicy(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size, "retention_days": p.SubscriptionRetentionDays})
}
func (s *Server) billingPolicy(c *gin.Context, user bool) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	if user {
		var n int64
		if err := s.Store.DB.WithContext(c.Request.Context()).Model(&store.NodeUser{}).Where("user_id=? AND node_id=? AND enabled=TRUE", portalUser(c).ID, id).Count(&n).Error; err != nil {
			fail(c, err)
			return
		}
		if n != 1 {
			fail(c, gorm.ErrRecordNotFound)
			return
		}
	}
	p, err := s.Store.NodeBillingPolicy(c.Request.Context(), id)
	if err != nil {
		commerceFail(c, err)
		return
	}
	rate, err := p.RateAt(time.Now().UTC())
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"policy": p, "curve": p.Curve(), "current_rate_millis": rate})
}
func (s *Server) saveBillingPolicy(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var input struct {
		ID             uint64             `json:"id"`
		BaseRateMillis int64              `json:"base_rate_millis"`
		Timezone       string             `json:"timezone"`
		Periods        []store.RatePeriod `json:"periods"`
	}
	if !bind(c, &input) {
		return
	}
	p := store.NodeBillingPolicy{ID: input.ID, BaseRateMillis: input.BaseRateMillis, Timezone: input.Timezone, Periods: input.Periods}
	if err := s.Store.SaveNodeBillingPolicy(c.Request.Context(), id, p, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	s.billingPolicy(c, false)
}
func (s *Server) billingHistory(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	page, size := pagination(c)
	rows := []store.NodeBillingPolicy{}
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("node_id=?", id).Order("effective_at DESC,id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	for i := range rows {
		rows[i].Periods = []store.RatePeriod{}
		if err := json.Unmarshal([]byte(rows[i].PeriodsJSON), &rows[i].Periods); err != nil {
			fail(c, err)
			return
		}
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
