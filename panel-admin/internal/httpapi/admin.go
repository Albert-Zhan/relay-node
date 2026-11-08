package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type nodeInput struct {
	TrafficResetDay int               `json:"traffic_reset_day"`
	CertificateID   uint64            `json:"certificate_id"`
	Name            string            `json:"name"`
	Address         string            `json:"address"`
	Protocol        string            `json:"protocol"`
	Enabled         bool              `json:"enabled"`
	SpeedLimit      float64           `json:"speed_limit"`
	TrafficLimit    int64             `json:"traffic_limit"`
	TrafficRate     float64           `json:"traffic_rate"`
	AllowedIPs      []string          `json:"allowed_ips"`
	Settings        protocol.Settings `json:"settings"`
}
type nodeView struct {
	AccessState           store.AccessState       `json:"access_state"`
	AuditRuntime          *store.NodeAuditRuntime `json:"audit_runtime"`
	AuditRuntimeFresh     bool                    `json:"audit_runtime_fresh"`
	Runtime               *store.NodeRuntime      `json:"runtime"`
	DesiredConfigRevision string                  `json:"desired_config_revision"`
	DesiredUsersRevision  string                  `json:"desired_users_revision"`
	DesiredRulesRevision  string                  `json:"desired_rules_revision"`
	RuntimeFresh          bool                    `json:"runtime_fresh"`
	store.Node
	Settings    protocol.Settings `json:"settings"`
	TrafficRate float64           `json:"traffic_rate"`
	Allowed     []string          `json:"allowed_ips"`
	Listening   bool              `json:"listening"`
	Online      bool              `json:"online"`
}
type userInput struct {
	Name       string     `json:"name"`
	Enabled    bool       `json:"enabled"`
	Quota      int64      `json:"quota"`
	SpeedLimit float64    `json:"speed_limit"`
	IPLimit    int        `json:"ip_limit"`
	ExpiresAt  *time.Time `json:"expires_at"`
	NodeIDs    []uint64   `json:"node_ids"`
}
type userView struct {
	AccessState store.AccessState `json:"access_state"`
	store.User
	NodeIDs        []uint64 `json:"node_ids"`
	PortalEmail    string   `json:"portal_email"`
	PortalDisabled bool     `json:"portal_disabled"`
}

func (s *Server) nodeConfigView(node store.Node) (nodeView, error) {
	if err := s.loadCertificateBinding(&node); err != nil {
		return nodeView{}, err
	}
	view := nodeView{AccessState: node.AccessState(), Node: node, TrafficRate: float64(node.RateMillis) / 1000, Allowed: []string{}}
	data, err := s.Store.Box.Open(node.SettingsCipher, "node.settings.v1")
	if err != nil {
		return view, err
	}
	if err = json.Unmarshal(data, &view.Settings); err != nil {
		return view, err
	}
	if err = json.Unmarshal([]byte(node.AllowedIPs), &view.Allowed); err != nil {
		return view, err
	}
	return view, nil
}
func (s *Server) nodeView(node store.Node) (nodeView, error) {
	view, err := s.nodeConfigView(node)
	if err != nil {
		return view, err
	}
	var runtime store.NodeRuntime
	if err = s.Store.DB.First(&runtime, "node_id = ?", node.ID).Error; err == nil {
		view.Runtime = &runtime
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return view, err
	}
	_, view.DesiredConfigRevision, err = s.nodeRuntimeData(node, view)
	if err != nil {
		return view, err
	}
	view.DesiredRulesRevision, err = s.currentRulesRevision(node.ID)
	if err != nil {
		return view, err
	}
	rows, e := s.nodeUserRows(context.Background(), node, view.Settings)
	if e != nil {
		return view, e
	}
	view.DesiredUsersRevision, err = digest(rows)
	if err != nil {
		return view, err
	}
	var auditRuntime store.NodeAuditRuntime
	if e := s.Store.DB.First(&auditRuntime, "node_id = ?", node.ID).Error; e == nil {
		view.AuditRuntime = &auditRuntime
		view.AuditRuntimeFresh = time.Since(auditRuntime.LastSeenAt) < time.Duration(max(180, runtime.ReportInterval*3))*time.Second
	} else if !errors.Is(e, gorm.ErrRecordNotFound) {
		return view, e
	}
	view.RuntimeFresh = runtimeFresh(view.Runtime)
	view.Listening = listenerOnline(view.Runtime)
	view.Online = node.AccessState() == store.AccessAvailable && view.Listening
	return view, nil
}

func (s *Server) listNodes(c *gin.Context) {
	page, size := pagination(c)
	query := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Node{}).Where("deleted_at IS NULL")
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		query = query.Where("name LIKE ? OR address LIKE ?", "%"+q+"%", "%"+q+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	nodes := []store.Node{}
	if err := query.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&nodes).Error; err != nil {
		fail(c, err)
		return
	}
	views := make([]nodeView, 0, len(nodes))
	for _, node := range nodes {
		view, err := s.nodeView(node)
		if err != nil {
			fail(c, err)
			return
		}
		view.Settings.ServerKey = ""
		view.Settings.VLESSKey = ""
		if view.Settings.Reality != nil {
			view.Settings.Reality.PrivateKey = ""
		}
		views = append(views, view)
	}
	writeJSON(c, 200, gin.H{"items": views, "total": total, "page": page, "page_size": size})
}
func (s *Server) getNode(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var node store.Node
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&node, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		fail(c, err)
		return
	}
	view, err := s.nodeView(node)
	if err != nil {
		fail(c, err)
		return
	}
	key, err := s.Store.Box.Open(node.KeyCipher, "node.key.v1")
	if err != nil {
		fail(c, err)
		return
	}
	yaml := fmt.Sprintf("ApiHost: %s\nApiKey: %s\nNodeID: %d\n", s.Config.PublicURL, key, id)
	writeJSON(c, 200, gin.H{"node": view, "api_key": string(key), "xrayr_config": yaml})
}

func (s *Server) saveNode(c *gin.Context) {
	var input nodeInput
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Address = strings.TrimSpace(input.Address)
	if input.Name == "" || len(input.Name) > 100 || !protocol.ValidAddress(input.Address) {
		bad(c, "请填写节点名称和有效的域名 / IP")
		return
	}
	if input.SpeedLimit < 0 || input.SpeedLimit > 1e6 || input.TrafficLimit < 0 || input.TrafficLimit > 1<<50 {
		bad(c, "流量 / 限速参数超出范围")
		return
	}
	if input.TrafficRate == 0 {
		input.TrafficRate = 1
	}
	if input.TrafficRate < 0.001 || input.TrafficRate > 100 {
		bad(c, "流量倍率必须在 0.001–100 之间")
		return
	}
	if len(input.AllowedIPs) > 64 {
		bad(c, "节点来源白名单最多 64 项")
		return
	}
	if input.AllowedIPs == nil {
		input.AllowedIPs = []string{}
	}
	for i, raw := range input.AllowedIPs {
		raw = strings.TrimSpace(raw)
		if ip, err := netip.ParseAddr(raw); err == nil {
			input.AllowedIPs[i] = ip.Unmap().String()
		} else if prefix, err := netip.ParsePrefix(raw); err == nil {
			input.AllowedIPs[i] = prefix.Masked().String()
		} else {
			bad(c, "节点来源白名单只接受 IP 或 CIDR")
			return
		}
	}
	if err := protocol.Validate(input.Protocol, &input.Settings); err != nil {
		bad(c, err.Error())
		return
	}
	if !s.validateCertificateBinding(c, input) {
		return
	}
	settings, _ := json.Marshal(input.Settings)
	allowed, _ := json.Marshal(input.AllowedIPs)
	node := store.Node{TrafficResetDay: input.TrafficResetDay, CertificateID: input.CertificateID, Name: input.Name, Address: input.Address, Protocol: input.Protocol, Enabled: input.Enabled, SpeedLimit: input.SpeedLimit, TrafficLimit: input.TrafficLimit, RateMillis: int64(math.Round(input.TrafficRate * 1000)), AllowedIPs: string(allowed), SettingsCipher: s.Store.Box.Seal(settings, "node.settings.v1")}
	if c.Param("id") != "" {
		id, ok := idFrom(c)
		if !ok {
			return
		}
		node.ID = id
	} else {
		key := secret.Token()
		node.APIKeyHash = secret.Hash(key)
		node.KeyCipher = s.Store.Box.Seal([]byte(key), "node.key.v1")
	}
	if err := s.Store.SaveNode(c.Request.Context(), &node, adminFrom(c).ID, c.ClientIP()); err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"id": node.ID})
}

func (s *Server) listUsers(c *gin.Context) {
	page, size := pagination(c)
	query := s.Store.DB.WithContext(c.Request.Context()).Model(&store.User{}).Where("deleted_at IS NULL")
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		query = query.Where("name LIKE ? OR id IN (SELECT user_id FROM portal_accounts WHERE email LIKE ?)", "%"+q+"%", "%"+q+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	users := []store.User{}
	if err := query.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&users).Error; err != nil {
		fail(c, err)
		return
	}
	ids := make([]uint64, 0, len(users))
	for _, user := range users {
		ids = append(ids, user.ID)
	}
	var bindings []store.NodeUser
	if len(ids) > 0 {
		if err := s.Store.DB.WithContext(c.Request.Context()).Where("user_id IN ? AND enabled = ?", ids, true).Order("node_id ASC").Find(&bindings).Error; err != nil {
			fail(c, err)
			return
		}
	}
	accounts := []store.PortalAccount{}
	if len(ids) > 0 {
		if err := s.Store.DB.WithContext(c.Request.Context()).Select("user_id", "email", "disabled").Where("user_id IN ?", ids).Find(&accounts).Error; err != nil {
			fail(c, err)
			return
		}
	}
	byAccount := make(map[uint64]store.PortalAccount)
	for _, account := range accounts {
		byAccount[account.UserID] = account
	}
	byUser := make(map[uint64][]uint64)
	for _, binding := range bindings {
		byUser[binding.UserID] = append(byUser[binding.UserID], binding.NodeID)
	}
	views := make([]userView, 0, len(users))
	for _, user := range users {
		assigned := byUser[user.ID]
		if assigned == nil {
			assigned = []uint64{}
		}
		views = append(views, userView{AccessState: user.AccessState(time.Now()), User: user, NodeIDs: assigned, PortalEmail: byAccount[user.ID].Email, PortalDisabled: byAccount[user.ID].Disabled})
	}
	writeJSON(c, 200, gin.H{"items": views, "total": total, "page": page, "page_size": size})
}
func (s *Server) getUser(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var user store.User
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		fail(c, err)
		return
	}
	data, err := s.Store.Box.Open(user.CredentialsCipher, "user.credentials.v1")
	if err != nil {
		fail(c, err)
		return
	}
	var credentials protocol.Credentials
	if json.Unmarshal(data, &credentials) != nil {
		fail(c, errors.New("invalid credentials"))
		return
	}
	writeJSON(c, 200, gin.H{"credentials": credentials})
}
func (s *Server) saveUser(c *gin.Context) {
	var input userInput
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 100 {
		bad(c, "用户名称长度必须在 1–100 字节之间")
		return
	}
	if input.Quota < 0 || input.Quota > 1<<50 || input.SpeedLimit < 0 || input.SpeedLimit > 1e6 || input.IPLimit < 0 || input.IPLimit > 10000 || len(input.NodeIDs) > 1000 {
		bad(c, "配额、限速或 IP 限制超出范围")
		return
	}
	seen := map[uint64]bool{}
	for _, id := range input.NodeIDs {
		if id == 0 || seen[id] {
			bad(c, "节点分配包含无效或重复 ID")
			return
		}
		seen[id] = true
	}
	user := store.User{Name: input.Name, Enabled: input.Enabled, Quota: input.Quota, SpeedLimit: input.SpeedLimit, IPLimit: input.IPLimit, ExpiresAt: input.ExpiresAt}
	if c.Param("id") != "" {
		id, ok := idFrom(c)
		if !ok {
			return
		}
		user.ID = id
	} else {
		credentials, _ := json.Marshal(protocol.Credentials{UUID: secret.UUID(), Password: secret.Token()})
		user.CredentialsCipher = s.Store.Box.Seal(credentials, "user.credentials.v1")
	}
	if err := s.Store.SaveUser(c.Request.Context(), &user, input.NodeIDs, adminFrom(c).ID, c.ClientIP()); err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"id": user.ID})
}

func (s *Server) mutation(c *gin.Context, resource, action string, values map[string]any) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var result *gorm.DB
		var model any = &store.User{}
		if resource == "node" {
			model = &store.Node{}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(model, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
			return err
		}
		if resource == "node" {
			result = tx.Model(&store.Node{}).Where("id = ? AND deleted_at IS NULL", id).Updates(values)
		} else {
			result = tx.Model(&store.User{}).Where("id = ? AND deleted_at IS NULL", id).Updates(values)
		}
		if result.Error != nil {
			return result.Error
		}
		if resource == "node" && action == "delete" {
			if err := tx.Delete(&store.NodeCertificate{}, "node_id = ?", id).Error; err != nil {
				return err
			}
		}
		return store.AuditTx(tx, adminFrom(c).ID, resource+"."+action, fmt.Sprint(id), c.ClientIP())
	})
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) deleteNode(c *gin.Context) {
	s.mutation(c, "node", "delete", map[string]any{"enabled": false, "deleted_at": time.Now().UTC()})
}
func (s *Server) deleteUser(c *gin.Context) {
	s.mutation(c, "user", "delete", map[string]any{"enabled": false, "deleted_at": time.Now().UTC()})
}
func (s *Server) resetNodeTraffic(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	if err := s.Store.ResetNodeTraffic(c.Request.Context(), id, adminFrom(c).ID, c.ClientIP(), time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) resetUserTraffic(c *gin.Context) {
	s.mutation(c, "user", "reset_traffic", map[string]any{"notification_traffic_epoch": gorm.Expr("notification_traffic_epoch + 1"), "upload": 0, "download": 0, "updated_at": time.Now().UTC()})
}
func (s *Server) rotateNodeKey(c *gin.Context) {
	key := secret.Token()
	s.mutation(c, "node", "rotate_key", map[string]any{"api_key_hash": secret.Hash(key), "key_cipher": s.Store.Box.Seal([]byte(key), "node.key.v1")})
}
func (s *Server) rotateUserCredentials(c *gin.Context) {
	credentials, _ := json.Marshal(protocol.Credentials{UUID: secret.UUID(), Password: secret.Token()})
	s.mutation(c, "user", "rotate_credentials", map[string]any{"credentials_cipher": s.Store.Box.Seal(credentials, "user.credentials.v1")})
}

func (s *Server) dashboard(c *gin.Context) {
	db := s.Store.DB.WithContext(c.Request.Context())
	var nodes, onlineNodes, listeningNodes, users, enabledUsers int64
	listening := func() *gorm.DB {
		return db.Model(&store.Node{}).Joins("JOIN node_runtimes r ON r.node_id = nodes.id").
			Where("nodes.deleted_at IS NULL AND r.listener_ready = ? AND r.state IN ? AND r.last_seen_at > DATE_SUB(UTC_TIMESTAMP(6), INTERVAL GREATEST(180,r.report_interval*3) SECOND)", true, []string{"running", "degraded"})
	}
	queries := []*gorm.DB{
		db.Model(&store.Node{}).Where("deleted_at IS NULL").Count(&nodes),
		listening().Count(&listeningNodes),
		listening().Scopes(store.EligibleNodeScope).Count(&onlineNodes),
		db.Model(&store.User{}).Where("deleted_at IS NULL").Count(&users),
		db.Model(&store.User{}).Scopes(store.EligibleUserScope(time.Now().UTC())).Count(&enabledUsers),
	}

	for _, q := range queries {
		if q.Error != nil {
			fail(c, q.Error)
			return
		}
	}
	var daily []struct {
		Day      string `json:"day"`
		Upload   int64  `json:"upload"`
		Download int64  `json:"download"`
	}
	if err := db.Model(&store.DailyUsage{}).Select("DATE_FORMAT(day, '%Y-%m-%d') AS day, SUM(upload) AS upload, SUM(download) AS download").Where("day >= ?", time.Now().UTC().AddDate(0, 0, -6).Format("2006-01-02")).Group("day").Order("day ASC").Scan(&daily).Error; err != nil {
		fail(c, err)
		return
	}
	var totals struct {
		Upload   int64 `json:"upload"`
		Download int64 `json:"download"`
	}
	if err := db.Model(&store.DailyUsage{}).Select("COALESCE(SUM(upload),0) AS upload, COALESCE(SUM(download),0) AS download").Scan(&totals).Error; err != nil {
		fail(c, err)
		return
	}
	online, err := s.readOnline(c)
	if err != nil {
		fail(c, err)
		return
	}
	uniqueUsers := map[uint64]bool{}
	uniqueIPs := map[string]bool{}
	for _, row := range online {
		uniqueUsers[row.UserID] = true
		uniqueIPs[row.IP] = true
	}
	writeJSON(c, 200, gin.H{"nodes": nodes, "online_nodes": onlineNodes, "listening_nodes": listeningNodes, "users": users, "enabled_users": enabledUsers, "online_users": len(uniqueUsers), "online_ips": len(uniqueIPs), "traffic": totals, "daily": daily, "public_url": s.Config.PublicURL})
}
func (s *Server) audits(c *gin.Context) {
	page, size := pagination(c)
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Audit{})
	var total int64
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	rows := []store.Audit{}
	if err := db.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
