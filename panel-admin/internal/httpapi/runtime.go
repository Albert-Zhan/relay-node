package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func digest(value any) (string, error) {
	raw, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (s *Server) nodeRuntimeData(ctx context.Context, node store.Node, view nodeView) (gin.H, string, error) {
	sort, custom := protocol.Runtime(node.Protocol, view.Settings)
	ext := gin.H{"version": 1, "traffic_version": 1, "traffic_time_version": 1, "status_version": 1, "audit_status_version": 1, "users_status_version": 1}
	data := gin.H{"sort": sort, "server": node.Address, "node_speedlimit": node.SpeedLimit, "custom_config": custom, "type": "Panel Admin", "version": "2026.11", "api_version": "sspanel-master-v1", "extensions": gin.H{"xrayr": ext}}
	if view.CertificateID != 0 {
		var profile store.Certificate
		if err := s.Store.DB.WithContext(ctx).First(&profile, view.CertificateID).Error; err != nil {
			return nil, "", err
		}
		host := view.Settings.ServerName
		if host == "" {
			host = node.Address
		}
		ext["certificate"] = gin.H{"source": "panel", "id": profile.ID, "revision": profile.Revision, "server_name": host}
	}
	revision, err := digest(data)
	if err != nil {
		return nil, "", err
	}
	ext["config_revision"] = revision
	return data, revision, nil
}
func (s *Server) currentRulesRevision(ctx context.Context, nodeID uint64) (string, error) {
	rules := []store.DetectionRule{}
	if err := s.Store.DB.WithContext(ctx).Where("deleted_at IS NULL AND enabled = ? AND (node_id = 0 OR node_id = ?)", true, nodeID).Order("id ASC").Find(&rules).Error; err != nil {
		return "", err
	}
	rows := []gin.H{}
	for _, r := range rules {
		rows = append(rows, gin.H{"id": r.ID, "match_type": r.MatchType, "value": r.Value, "action": r.Action})
	}
	return digest(rows)
}
func (s *Server) managedTraffic(c *gin.Context) {
	var body struct {
		BatchID     string          `json:"batch_id"`
		Data        []store.Traffic `json:"data"`
		CollectedAt *int64          `json:"collected_at"`
	}
	if !bind(c, &body) {
		return
	}
	if !validDetectionID(body.BatchID) || len(body.Data) == 0 || len(body.Data) > 500 {
		nodeError(c, 400, "Invalid traffic batch.")
		return
	}
	var collected *time.Time
	if body.CollectedAt != nil {
		at := time.Unix(*body.CollectedAt, 0).UTC()
		collected = &at
	}
	if err := s.Store.ApplyTrafficBatchAt(c.Request.Context(), nodeFrom(c).ID, body.BatchID, body.Data, collected); err != nil {
		if errors.Is(err, store.ErrBatchConflict) {
			nodeError(c, 409, "Traffic batch content conflict.")
		} else {
			nodeError(c, 503, "Traffic batch rejected.")
		}
		return
	}
	writeJSON(c, 200, gin.H{"ok": true, "batch_id": body.BatchID})
}
func validRevision(v string) bool {
	if v == "" {
		return true
	}
	b, e := hex.DecodeString(v)
	return e == nil && len(b) == 32 && strings.ToLower(v) == v
}
func (s *Server) managedRuntime(c *gin.Context) {
	var input store.NodeRuntime
	if !bind(c, &input) {
		return
	}
	now := time.Now().UTC()
	states := map[string]bool{"running": true, "suspended": true, "waiting_certificate": true, "degraded": true, "stopped": true}
	storageErrors := map[string]bool{"": true, "traffic_queue_write_failed": true, "traffic_queue_read_failed": true, "traffic_queue_ack_failed": true}
	valid := states[input.State] && input.ObservedAt > 0 && input.ObservedAt <= now.Unix()+300 && input.ReportInterval >= 1 && input.ReportInterval <= 86400 && input.PendingBatches >= 0 && input.PendingBatches <= 100000 && input.PendingBytes >= 0 && input.UnsavedBytes >= 0 && input.StorageBytes >= 0 && validRevision(input.AppliedConfigRevision) && validRevision(input.AppliedRulesRevision) && (input.LastError == "" || input.LastError == "configuration_sync_failed") && (input.TrafficError == "" || input.TrafficError == "report_failed") && storageErrors[input.StorageError]
	valid = valid && input.UsersStatusVersion >= 0 && input.UsersStatusVersion <= 1 && (input.UsersStatusVersion == 1 || input.AppliedUsersRevision == "" && input.UsersError == "") && validRevision(input.AppliedUsersRevision) && (input.UsersError == "" || input.UsersError == "users_fetch_failed" || input.UsersError == "users_apply_failed")
	for _, v := range []string{input.XrayrVersion, input.CoreVersion} {
		valid = valid && len(v) > 0 && len(v) <= 64 && !strings.ContainsFunc(v, unicode.IsControl)
	}
	if input.ListenerReady && (input.State != "running" && input.State != "degraded") {
		valid = false
	}
	if input.OldestPendingAt != nil && input.OldestPendingAt.Unix() > now.Unix()+300 {
		valid = false
	}

	if input.AuditStatusVersion < 0 || input.AuditStatusVersion > 1 {
		valid = false
	}
	if input.AuditStatusVersion == 1 {
		auditErrors := map[string]bool{"": true, "audit_queue_write_failed": true, "audit_queue_read_failed": true, "audit_queue_ack_failed": true}
		valid = valid && input.AuditPendingEvents >= 0 && input.AuditPendingEvents <= 100000 && input.AuditPendingHits >= 0 && input.AuditStorageBytes >= 0 && input.AuditBufferedEvents >= 0 && input.AuditBufferedEvents <= 12288 && input.AuditBufferedHits >= 0 && input.AuditDroppedTotal >= 0 && (input.AuditLastError == "" || input.AuditLastError == "audit_report_failed") && auditErrors[input.AuditStorageError]
		for _, v := range []*time.Time{input.AuditOldestPendingAt, input.AuditLastSuccessAt} {
			if v != nil && (v.Unix() <= 0 || v.Unix() > now.Unix()+300) {
				valid = false
			}
		}
	}
	if !valid {
		nodeError(c, 400, "Invalid runtime status.")
		return
	}
	input.NodeID = nodeFrom(c).ID
	input.LastSeenAt = now
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		// Serialize status updates and reject an older observation arriving late.
		var node store.Node
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&node, input.NodeID).Error; err != nil {
			return err
		}
		var old store.NodeRuntime
		err := tx.First(&old, "node_id = ?", input.NodeID).Error
		if err == nil && old.ObservedAt > input.ObservedAt {
			return nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Save(&input).Error; err != nil {
			return err
		}
		if input.AuditStatusVersion == 1 {
			audit := store.NodeAuditRuntime{NodeID: input.NodeID, ObservedAt: input.ObservedAt, LastSeenAt: now, PendingEvents: input.AuditPendingEvents, PendingHits: input.AuditPendingHits, StorageBytes: input.AuditStorageBytes, BufferedEvents: input.AuditBufferedEvents, BufferedHits: input.AuditBufferedHits, DroppedTotal: input.AuditDroppedTotal, OldestPendingAt: input.AuditOldestPendingAt, LastSuccessAt: input.AuditLastSuccessAt, LastError: input.AuditLastError, StorageError: input.AuditStorageError}
			return tx.Save(&audit).Error
		}
		return nil
	})
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func runtimeFresh(r *store.NodeRuntime) bool {
	return r != nil && time.Since(r.LastSeenAt) < time.Duration(max(180, r.ReportInterval*3))*time.Second
}

func listenerOnline(r *store.NodeRuntime) bool {
	return runtimeFresh(r) && r.ListenerReady && (r.State == "running" || r.State == "degraded")
}
