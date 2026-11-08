package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/certificates"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type certificateInput struct {
	Name        string            `json:"name"`
	Source      string            `json:"source"`
	Domains     []string          `json:"domains"`
	Provider    string            `json:"provider"`
	Email       string            `json:"email"`
	Staging     bool              `json:"staging"`
	Credentials map[string]string `json:"credentials"`
	Fullchain   string            `json:"fullchain"`
	PrivateKey  string            `json:"private_key"`
}
type certificateView struct {
	store.Certificate
	Domains []string                `json:"domains"`
	Email   string                  `json:"email"`
	Staging bool                    `json:"staging"`
	Nodes   []store.NodeCertificate `json:"nodes"`
}

func (s *Server) certManager() *certificates.Manager { return &certificates.Manager{Store: s.Store} }
func (s *Server) listCertificates(c *gin.Context) {
	var rows []store.Certificate
	if err := s.Store.DB.WithContext(c.Request.Context()).Order("id DESC").Limit(500).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	views := make([]certificateView, 0, len(rows))
	for _, p := range rows {
		var domains []string
		var cfg certificates.Config
		raw, err := s.Store.Box.Open(p.ConfigCipher, "certificate.config.v1")
		if err != nil || json.Unmarshal(raw, &cfg) != nil || json.Unmarshal([]byte(p.Domains), &domains) != nil {
			fail(c, errors.New("certificate storage"))
			return
		}
		nodes := []store.NodeCertificate{}
		if err = s.Store.DB.WithContext(c.Request.Context()).Where("certificate_id = ?", p.ID).Find(&nodes).Error; err != nil {
			fail(c, err)
			return
		}
		views = append(views, certificateView{Certificate: p, Domains: domains, Email: cfg.Email, Staging: cfg.Staging, Nodes: nodes})
	}
	writeJSON(c, 200, gin.H{"items": views})
}
func (s *Server) saveCertificate(c *gin.Context) {
	var input certificateInput
	if !bind(c, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 100 || (input.Source != "dns" && input.Source != "upload") {
		bad(c, "请填写证书名称，来源为 dns 或 upload")
		return
	}
	domains, err := certificates.Domains(input.Domains)
	if err != nil {
		bad(c, err.Error())
		return
	}
	var old store.Certificate
	cfg := certificates.Config{Email: strings.TrimSpace(input.Email), Staging: input.Staging, Credentials: input.Credentials}
	if c.Param("id") != "" {
		id, ok := idFrom(c)
		if !ok {
			return
		}
		if err = s.Store.DB.WithContext(c.Request.Context()).First(&old, id).Error; err != nil {
			fail(c, err)
			return
		}
		var previous certificates.Config
		raw, e := s.Store.Box.Open(old.ConfigCipher, "certificate.config.v1")
		if e != nil || json.Unmarshal(raw, &previous) != nil {
			fail(c, errors.New("certificate config"))
			return
		}
		encoded, _ := json.Marshal(domains)
		if old.Domains != string(encoded) || old.Source != input.Source || old.Provider != input.Provider || previous.Email != cfg.Email || previous.Staging != cfg.Staging {
			bad(c, "现有证书的域名、来源、服务商和 ACME 账户信息不可变；请新建证书后重新绑定")
			return
		}
		if len(cfg.Credentials) == 0 {
			cfg.Credentials = previous.Credentials
		}
	}
	if input.Source == "dns" {
		if _, err = mail.ParseAddress(cfg.Email); err != nil {
			bad(c, "请填写有效 ACME 邮箱")
			return
		}
		if len(cfg.Credentials) > 5 {
			bad(c, "DNS 凭据字段过多")
			return
		}
		for k, v := range cfg.Credentials {
			if len(k) > 64 || len(v) > 4096 {
				bad(c, "DNS 凭据过长")
				return
			}
		}
		if certificates.ValidateProvider(input.Provider, cfg) != nil {
			bad(c, "DNS 凭据不完整或服务商无效")
			return
		}
		if input.Fullchain != "" || input.PrivateKey != "" {
			bad(c, "自动签发模式不接受上传私钥")
			return
		}
	} else if old.ID == 0 || input.Fullchain != "" || input.PrivateKey != "" {
		if _, _, err = certificates.Validate(certificates.Material{Fullchain: input.Fullchain, PrivateKey: input.PrivateKey}, domains, time.Now().UTC()); err != nil {
			bad(c, err.Error())
			return
		}
	}
	encoded, _ := json.Marshal(domains)
	configJSON, _ := json.Marshal(cfg)
	p := store.Certificate{Name: input.Name, Source: input.Source, Domains: string(encoded), Provider: input.Provider, ConfigCipher: s.Store.Box.Seal(configJSON, "certificate.config.v1"), ConfigVersion: 1, NextCheckAt: time.Now().UTC()}
	err = s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		action := "certificate.create"
		if old.ID != 0 {
			action = "certificate.update"
			var locked store.Certificate
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, old.ID).Error; e != nil {
				return e
			}
			if locked.ConfigVersion != old.ConfigVersion {
				return errors.New("concurrent certificate edit")
			}
			p = locked
			p.Name = input.Name
			p.ConfigVersion++
			p.ConfigCipher = s.Store.Box.Seal(configJSON, "certificate.config.v1")
			p.NextCheckAt = time.Now().UTC()
		}
		if e := tx.Save(&p).Error; e != nil {
			return e
		}
		if p.Source == "upload" && input.Fullchain != "" {
			manager := &certificates.Manager{Store: &store.Store{DB: tx, Box: s.Store.Box}}
			if e := manager.Publish(c.Request.Context(), p.ID, p.ConfigVersion, certificates.Material{Fullchain: input.Fullchain, PrivateKey: input.PrivateKey}); e != nil {
				return e
			}
		}
		return store.AuditTx(tx, adminFrom(c).ID, action, fmt.Sprint(p.ID), c.ClientIP())
	})
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"id": p.ID})
}
func (s *Server) checkCertificate(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var p store.Certificate
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, id).Error; e != nil {
			return e
		}
		if p.Source != "dns" {
			return errors.New("uploaded certificates cannot be renewed")
		}
		if e := tx.Model(&p).Update("next_check_at", time.Now().UTC()).Error; e != nil {
			return e
		}
		return store.AuditTx(tx, adminFrom(c).ID, "certificate.check", fmt.Sprint(id), c.ClientIP())
	})
	if err != nil {
		bad(c, "仅自动签发证书支持续期检查，或证书不存在")
		return
	}
	writeJSON(c, 202, gin.H{"queued": true})
}
func (s *Server) deleteCertificate(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	err := s.Store.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var p store.Certificate
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, id).Error; e != nil {
			return e
		}
		var count int64
		if e := tx.Model(&store.NodeCertificate{}).Where("certificate_id = ?", id).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return errors.New("certificate is assigned")
		}
		if e := tx.Delete(&p).Error; e != nil {
			return e
		}
		return store.AuditTx(tx, adminFrom(c).ID, "certificate.delete", fmt.Sprint(id), c.ClientIP())
	})
	if err != nil {
		bad(c, "证书仍绑定节点或删除失败，请先解除绑定")
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) nodeCertificate(c *gin.Context) {
	node := nodeFrom(c)
	if !activeNode(c, node) {
		return
	}
	var binding store.NodeCertificate
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&binding, "node_id = ?", node.ID).Error; err != nil {
		nodeError(c, 404, "Certificate not assigned.")
		return
	}
	var p store.Certificate
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&p, binding.CertificateID).Error; err != nil {
		nodeError(c, 503, "Certificate unavailable.")
		return
	}
	material, err := s.certManager().Material(c.Request.Context(), p.ID, p.Revision)
	if err != nil {
		nodeError(c, 503, "Certificate unavailable.")
		return
	}
	if material == nil {
		nodeError(c, 409, "Certificate pending.")
		return
	}
	if p.NotAfter == nil || !time.Now().Before(*p.NotAfter) {
		nodeError(c, 409, "Certificate expired.")
		return
	}
	c.Header("Cache-Control", "no-store")
	writeJSON(c, 200, gin.H{"id": p.ID, "revision": p.Revision, "fingerprint": p.Fingerprint, "not_after": p.NotAfter, "fullchain": material.Fullchain, "private_key": material.PrivateKey})
}
func (s *Server) reportCertificate(c *gin.Context) {
	node := nodeFrom(c)
	if !activeNode(c, node) {
		return
	}
	var input struct {
		ID          uint64 `json:"id"`
		Revision    uint64 `json:"revision"`
		Fingerprint string `json:"fingerprint"`
		Status      string `json:"status"`
	}
	if !bind(c, &input) {
		return
	}
	if input.Status != "applied" && input.Status != "failed" && input.Status != "waiting" {
		bad(c, "证书状态无效")
		return
	}
	var binding store.NodeCertificate
	if s.Store.DB.WithContext(c.Request.Context()).First(&binding, "node_id = ? AND certificate_id = ?", node.ID, input.ID).Error != nil {
		nodeError(c, 403, "Certificate not assigned.")
		return
	}
	values := map[string]any{"status": input.Status, "reported_at": time.Now().UTC(), "last_error": ""}
	if input.Status == "applied" {
		var v store.CertificateVersion
		if s.Store.DB.WithContext(c.Request.Context()).First(&v, "certificate_id = ? AND revision = ?", input.ID, input.Revision).Error != nil || v.Fingerprint != input.Fingerprint {
			bad(c, "证书版本或指纹无效")
			return
		}
		values["applied_revision"] = input.Revision
		values["fingerprint"] = input.Fingerprint
	} else {
		values["last_error"] = "节点尚未应用目标证书，请检查节点日志"
	}
	query := s.Store.DB.WithContext(c.Request.Context()).Model(&store.NodeCertificate{}).Where("node_id = ? AND certificate_id = ?", node.ID, input.ID)
	if input.Status == "applied" {
		query = query.Where("applied_revision <= ?", input.Revision)
	}
	result := query.Updates(values)
	if result.Error != nil {
		fail(c, result.Error)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) managedNodeAuth(c *gin.Context) {
	// Only the direct peer can attest to TLS termination. PublicURL and headers
	// supplied by an untrusted caller are not proof of an encrypted connection.
	if c.Request.TLS == nil {
		host, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
		peer := net.ParseIP(host)
		trusted := false
		for _, value := range s.Config.TrustedProxies {
			if ip := net.ParseIP(value); ip != nil && ip.Equal(peer) {
				trusted = true
			}
			if _, network, err := net.ParseCIDR(value); err == nil && network.Contains(peer) {
				trusted = true
			}
		}
		development := false
		if origin, err := url.Parse(s.Config.PublicURL); err == nil && origin.Scheme == "http" && peer != nil && peer.IsLoopback() {
			ip := net.ParseIP(origin.Hostname())
			development = origin.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
		}
		if peer == nil || !(development || trusted && c.GetHeader("X-Forwarded-Proto") == "https") {
			nodeError(c, http.StatusForbidden, "HTTPS required.")
			return
		}
	}
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		nodeError(c, 401, "Invalid request.")
		return
	}
	key := strings.TrimPrefix(auth, "Bearer ")
	if len(key) != 64 {
		nodeError(c, 401, "Invalid request.")
		return
	}
	if !s.authenticateNode(c, key) {
		return
	}
	c.Next()
}
func (s *Server) validateCertificateBinding(c *gin.Context, input nodeInput) bool {
	if input.CertificateID == 0 {
		return true
	}
	if input.Settings.Security != "tls" {
		bad(c, "只有普通 TLS 节点可绑定托管证书")
		return false
	}
	var p store.Certificate
	if s.Store.DB.WithContext(c.Request.Context()).First(&p, input.CertificateID).Error != nil {
		bad(c, "证书不存在")
		return false
	}
	var domains []string
	host := input.Settings.ServerName
	if host == "" {
		host = input.Address
	}
	if json.Unmarshal([]byte(p.Domains), &domains) != nil || !certificates.Covers(domains, host) {
		bad(c, "证书域名未覆盖节点 TLS SNI / 连接域名")
		return false
	}
	return true
}
func (s *Server) loadCertificateBinding(ctx context.Context, node *store.Node) error {
	var b store.NodeCertificate
	err := s.Store.DB.WithContext(ctx).First(&b, "node_id = ?", node.ID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	node.CertificateID = b.CertificateID
	node.CertificateStatus = &b
	return nil
}
