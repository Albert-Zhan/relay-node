package httpapi

import (
	"strconv"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (s *Server) getDetectionRetention(c *gin.Context) {
	var p store.DetectionRetention
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&p, 1).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, p)
}
func (s *Server) saveDetectionRetention(c *gin.Context) {
	var input struct {
		Enabled         bool `json:"enabled"`
		KeepDays        int  `json:"keep_days"`
		BatchSize       int  `json:"batch_size"`
		IntervalMinutes int  `json:"interval_minutes"`
	}
	if !bind(c, &input) {
		return
	}
	if input.KeepDays < 1 || input.KeepDays > 3650 || input.BatchSize < 100 || input.BatchSize > 5000 || input.IntervalMinutes < 1 || input.IntervalMinutes > 1440 {
		bad(c, "保留天数 1–3650，批次 100–5000，间隔 1–1440 分钟")
		return
	}
	now := time.Now().UTC()
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&store.DetectionRetention{}).Where("id = 1").Updates(map[string]any{"enabled": input.Enabled, "keep_days": input.KeepDays, "batch_size": input.BatchSize, "interval_minutes": input.IntervalMinutes, "next_run_at": now, "updated_at": now, "last_error": ""}).Error; err != nil {
			return err
		}
		return tx.Create(&store.Audit{AdminID: adminFrom(c).ID, Action: "detection.retention", Resource: "1", IP: c.ClientIP(), CreatedAt: now}).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	s.getDetectionRetention(c)
}
func (s *Server) detectionStatus(c *gin.Context) {
	type row struct {
		store.NodeAuditRuntime
		NodeName       string `json:"node_name"`
		ReportInterval int    `json:"-"`
		Fresh          bool   `gorm:"-" json:"fresh"`
	}
	rows := []row{}
	q := s.Store.DB.WithContext(c.Request.Context()).Model(&store.NodeAuditRuntime{}).Select("node_audit_runtimes.*,nodes.name AS node_name,node_runtimes.report_interval").Joins("JOIN nodes ON nodes.id = node_audit_runtimes.node_id").Joins("JOIN node_runtimes ON node_runtimes.node_id = nodes.id").Where("nodes.deleted_at IS NULL")
	if raw := c.Query("node_id"); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			bad(c, "节点 ID 无效")
			return
		}
		q = q.Where("nodes.id = ?", id)
	}
	if err := q.Order("node_audit_runtimes.node_id ASC").Limit(500).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	for i := range rows {
		rows[i].Fresh = time.Since(rows[i].LastSeenAt) < time.Duration(max(180, rows[i].ReportInterval*3))*time.Second
	}
	writeJSON(c, 200, gin.H{"items": rows, "limit": 500})
}
