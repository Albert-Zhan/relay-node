package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/audit"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type detectionInput struct {
	Name      string `json:"name"`
	MatchType string `json:"match_type"`
	Value     string `json:"value"`
	Action    string `json:"action"`
	Enabled   bool   `json:"enabled"`
	NodeID    uint64 `json:"node_id"`
}

func (s *Server) listDetectionRules(c *gin.Context) {
	page, size := pagination(c)
	q := s.Store.DB.WithContext(c.Request.Context()).Model(&store.DetectionRule{}).Where("deleted_at IS NULL")
	if name := strings.TrimSpace(c.Query("q")); name != "" {
		q = q.Where("name LIKE ?", "%"+name+"%")
	}
	var total int64
	rows := []store.DetectionRule{}
	if err := q.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := q.Order("id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
func (s *Server) saveDetectionRule(c *gin.Context) {
	var input detectionInput
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 100 {
		bad(c, "规则名称需要 1–100 字节")
		return
	}
	matcher, err := audit.Compile(input.MatchType, input.Value, input.Action)
	if err != nil {
		bad(c, err.Error())
		return
	}
	if input.NodeID != 0 {
		var node store.Node
		if err = s.Store.DB.WithContext(c.Request.Context()).First(&node, "id = ? AND deleted_at IS NULL", input.NodeID).Error; err != nil {
			bad(c, "节点不存在")
			return
		}
	}
	var row store.DetectionRule
	var id uint64
	if c.Param("id") != "" {
		var ok bool
		id, ok = idFrom(c)
		if !ok {
			return
		}
	}
	err = s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		// Serialize rule writes to enforce the total limit even with concurrent admins.
		var lock struct{ Name string }
		if err := tx.Table("panel_meta").Clauses(clause.Locking{Strength: "UPDATE"}).Where("name = ?", "master_key_fingerprint").Take(&lock).Error; err != nil {
			return err
		}
		if id != 0 {
			if err := tx.First(&row, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
				return err
			}
		} else {
			var count int64
			if err := tx.Model(&store.DetectionRule{}).Where("deleted_at IS NULL").Count(&count).Error; err != nil {
				return err
			}
			if count >= audit.MaxRules {
				return fmt.Errorf("rule limit reached")
			}
		}
		row.Name = input.Name
		row.MatchType = matcher.Kind
		row.Value = matcher.Value
		row.Action = matcher.Action
		row.Enabled = input.Enabled
		row.NodeID = input.NodeID
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		return tx.Create(&store.Audit{AdminID: adminFrom(c).ID, Action: "detection.save", Resource: fmt.Sprint(row.ID), IP: c.ClientIP(), CreatedAt: time.Now().UTC()}).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, row)
}
func (s *Server) deleteDetectionRule(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&store.DetectionRule{}).Where("id = ? AND deleted_at IS NULL", id).Updates(map[string]any{"enabled": false, "deleted_at": time.Now().UTC(), "updated_at": time.Now().UTC()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Create(&store.Audit{AdminID: adminFrom(c).ID, Action: "detection.delete", Resource: fmt.Sprint(id), IP: c.ClientIP(), CreatedAt: time.Now().UTC()}).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) testDetectionRule(c *gin.Context) {
	var input struct {
		MatchType   string `json:"match_type"`
		Value       string `json:"value"`
		Action      string `json:"action"`
		Destination string `json:"destination"`
	}
	if !bind(c, &input) {
		return
	}
	matcher, err := audit.Compile(input.MatchType, input.Value, input.Action)
	if err != nil {
		bad(c, err.Error())
		return
	}
	if !validDestination(input.Destination) {
		bad(c, "目标格式为 tcp:example.com:443 或 udp:[::1]:53")
		return
	}
	writeJSON(c, 200, gin.H{"matched": matcher.Match(input.Destination)})
}
func (s *Server) nodeDetectionRules(c *gin.Context) {
	// Legacy clients may omit node_id; authentication still scopes rules to their key.
	if c.Query("node_id") != "" && !s.matchNode(c) {
		return
	}
	node := nodeFrom(c)
	if !activeNode(c, node) {
		return
	}
	rows := []store.DetectionRule{}
	err := s.Store.DB.WithContext(c.Request.Context()).Where("deleted_at IS NULL AND enabled = ? AND (node_id = 0 OR node_id = ?)", true, node.ID).Order("id ASC").Limit(audit.MaxRules + 1).Find(&rows).Error
	if err != nil || len(rows) > audit.MaxRules {
		nodeError(c, 503, "Rules unavailable.")
		return
	}
	out := []gin.H{}
	for _, r := range rows {
		if c.Query("audit_version") != "1" {
			// Structured and log-only rules require the versioned extension. Never send
			// empty regex to an old client, which would block every connection.
			if r.MatchType == "regex" && r.Action == "block" {
				out = append(out, gin.H{"id": r.ID, "regex": r.Value, "type": 1})
			}
			continue
		}
		out = append(out, gin.H{"id": r.ID, "match_type": r.MatchType, "value": r.Value, "action": r.Action})
	}
	etag(c, out)
}
func validDestination(v string) bool {
	if len(v) == 0 || len(v) > 512 || strings.ContainsFunc(v, unicode.IsControl) {
		return false
	}
	network, address, ok := strings.Cut(v, ":")
	if !ok || (network != "tcp" && network != "udp") {
		return false
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}
func (s *Server) nodeDetectionLogs(c *gin.Context) {
	if !s.matchNode(c) {
		return
	}
	var input struct {
		Data []struct {
			RuleID      uint64 `json:"list_id"`
			UserID      uint64 `json:"user_id"`
			EventID     string `json:"event_id"`
			Destination string `json:"destination"`
			Action      string `json:"action"`
			Count       int64  `json:"count"`
			FirstSeen   int64  `json:"first_seen"`
			LastSeen    int64  `json:"last_seen"`
		} `json:"data"`
	}
	if !bind(c, &input) {
		return
	}
	if input.Data == nil || len(input.Data) > 200 {
		nodeError(c, 400, "Invalid data.")
		return
	}
	node := nodeFrom(c)
	now := time.Now().UTC()
	rows := make([]store.DetectionLog, 0, len(input.Data))
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		for _, item := range input.Data {
			var rule store.DetectionRule
			var user store.NodeUser
			if err := tx.First(&rule, item.RuleID).Error; item.RuleID == 0 || err != nil {
				return fmt.Errorf("unknown rule")
			}
			if err := tx.First(&user, "node_id = ? AND user_id = ?", node.ID, item.UserID).Error; err != nil {
				return fmt.Errorf("unknown user")
			}
			if item.EventID == "" {
				// Legacy SSPanel reports carry only IDs and have no retry identity.
				if item.Destination != "" || item.Action != "" || item.Count != 0 || item.FirstSeen != 0 || item.LastSeen != 0 {
					return fmt.Errorf("missing event ID")
				}
				item.EventID = newDetectionID()
				item.Action = "block"
				item.Count = 1
				item.FirstSeen = now.Unix()
				item.LastSeen = now.Unix()
			} else {
				if !validDetectionID(item.EventID) {
					return fmt.Errorf("invalid event ID")
				}
				if !validDestination(item.Destination) || item.Count <= 0 || item.Count > 1_000_000_000 || item.FirstSeen <= 0 || item.LastSeen < item.FirstSeen || item.LastSeen > now.Unix()+300 || (item.Action != "block" && item.Action != "log") {
					return fmt.Errorf("invalid event")
				}
			}
			rows = append(rows, store.DetectionLog{NodeID: node.ID, UserID: item.UserID, RuleID: item.RuleID, EventID: item.EventID, RuleName: rule.Name, Destination: item.Destination, Action: item.Action, Count: item.Count, FirstSeen: time.Unix(item.FirstSeen, 0).UTC(), LastSeen: time.Unix(item.LastSeen, 0).UTC(), CreatedAt: now})
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "node_id"}, {Name: "event_id"}}, DoNothing: true}).Create(&rows).Error
	})
	if err != nil {
		nodeError(c, 400, "Detection report rejected.")
		return
	}
	nodeOK(c, nil)
}
func (s *Server) listDetectionLogs(c *gin.Context) {
	page, size := pagination(c)
	q := s.Store.DB.WithContext(c.Request.Context()).Model(&store.DetectionLog{})
	for _, field := range []string{"node_id", "user_id", "rule_id"} {
		if v := c.Query(field); v != "" {
			id, err := strconv.ParseUint(v, 10, 64)
			if err != nil || id == 0 {
				bad(c, "筛选 ID 无效")
				return
			}
			q = q.Where(field+" = ?", id)
		}
	}
	if action := c.Query("action"); action != "" {
		if action != "block" && action != "log" {
			bad(c, "动作无效")
			return
		}
		q = q.Where("action = ?", action)
	}
	if v := strings.TrimSpace(c.Query("q")); v != "" {
		q = q.Where("destination LIKE ? OR rule_name LIKE ?", "%"+v+"%", "%"+v+"%")
	}
	var total int64
	rows := []store.DetectionLog{}
	if err := q.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := q.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
func (s *Server) cleanupDetectionLogs(c *gin.Context) {
	var input struct {
		Days int `json:"days"`
	}
	if !bind(c, &input) {
		return
	}
	if input.Days < 1 || input.Days > 3650 {
		bad(c, "保留天数需要在 1–3650 之间")
		return
	}
	var removed int64
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var ids []uint64
		if err := tx.Model(&store.DetectionLog{}).Where("created_at < ?", time.Now().UTC().AddDate(0, 0, -input.Days)).Order("id ASC").Limit(5000).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			result := tx.Where("id IN ?", ids).Delete(&store.DetectionLog{})
			if result.Error != nil {
				return result.Error
			}
			removed = result.RowsAffected
		}
		return tx.Create(&store.Audit{AdminID: adminFrom(c).ID, Action: "detection.cleanup", Resource: fmt.Sprint(removed), IP: c.ClientIP(), CreatedAt: time.Now().UTC()}).Error
	})
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"deleted": removed, "limit": 5000})
}

func newDetectionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func validDetectionID(v string) bool {
	if len(v) != 36 || v[8] != '-' || v[13] != '-' || v[18] != '-' || v[23] != '-' || strings.ToLower(v) != v || v == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	b, err := hex.DecodeString(strings.ReplaceAll(v, "-", ""))
	return err == nil && len(b) == 16
}
