package httpapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) registerSupportAPI(admin, user *gin.RouterGroup) {
	user.GET("/tickets", func(c *gin.Context) { s.listTickets(c, false) })
	user.POST("/tickets", s.createTicket)
	user.GET("/tickets/:id", func(c *gin.Context) { s.ticketDetail(c, false) })
	user.POST("/tickets/:id/:action", func(c *gin.Context) { s.mutateTicket(c, false) })
	admin.GET("/support/tickets", func(c *gin.Context) { s.listTickets(c, true) })
	admin.GET("/support/tickets/:id", func(c *gin.Context) { s.ticketDetail(c, true) })
	admin.POST("/support/tickets/:id/:action", func(c *gin.Context) { s.mutateTicket(c, true) })
	s.Router.GET("/api/public/help", func(c *gin.Context) { s.listHelp(c, true) })
	s.Router.GET("/api/public/help/:id", func(c *gin.Context) { s.getHelp(c, true) })
	admin.GET("/help", func(c *gin.Context) { s.listHelp(c, false) })
	admin.POST("/help", s.saveHelp)
	admin.PUT("/help/:id", s.saveHelp)
	s.Router.GET("/api/public/clients", func(c *gin.Context) { s.listClientGuides(c, true) })
	admin.GET("/client-guides", func(c *gin.Context) { s.listClientGuides(c, false) })
	admin.POST("/client-guides", s.saveClientGuide)
	admin.PUT("/client-guides/:id", s.saveClientGuide)
	admin.GET("/maintenance", s.listMaintenance)
	admin.POST("/maintenance", s.saveMaintenance)
	admin.PUT("/maintenance/:id", s.saveMaintenance)
	user.GET("/status", s.portalStatus)
	user.GET("/usage", s.portalUsage)
	user.GET("/subscription/qr", s.portalSubscriptionQR)
	user.GET("/connections/:id/qr", s.portalConnectionQR)
}
func (s *Server) listTickets(c *gin.Context, admin bool) {
	page, size := pagination(c)
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.SupportTicket{})
	if !admin {
		db = db.Where("user_id = ?", portalUser(c).ID)
	} else if v := c.Query("user_id"); v != "" {
		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil || id == 0 {
			bad(c, "无效用户编号")
			return
		}
		db = db.Where("user_id = ?", id)
	}
	if status := c.Query("status"); status != "" {
		db = db.Where("status = ?", status)
	}
	var total int64
	rows := []store.SupportTicket{}
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Order("updated_at DESC,id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
func (s *Server) createTicket(c *gin.Context) {
	user := portalUser(c)
	if !s.portalLimit(c, fmt.Sprintf("ticket-create:%d", user.ID), 5, 3600) {
		return
	}
	var input struct {
		Subject   string `json:"subject"`
		Category  string `json:"category"`
		Body      string `json:"body"`
		RequestID string `json:"request_id"`
	}
	if !bind(c, &input) {
		return
	}
	row, err := s.Store.CreateTicket(c.Request.Context(), user.ID, portalAccount(c).SessionVersion, input.Subject, input.Category, input.Body, input.RequestID, c.ClientIP())
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 201, row)
}
func (s *Server) ownedTicket(c *gin.Context, admin bool) (store.SupportTicket, bool) {
	var row store.SupportTicket
	id, ok := idFrom(c)
	if !ok {
		return row, false
	}
	db := s.Store.DB.WithContext(c.Request.Context()).Where("id = ?", id)
	if !admin {
		db = db.Where("user_id = ?", portalUser(c).ID)
	}
	if err := db.First(&row).Error; err != nil {
		fail(c, err)
		return row, false
	}
	return row, true
}
func (s *Server) ticketDetail(c *gin.Context, admin bool) {
	ticket, ok := s.ownedTicket(c, admin)
	if !ok {
		return
	}
	db := s.Store.DB.WithContext(c.Request.Context()).Where("ticket_id = ?", ticket.ID)
	if v := c.Query("before_id"); v != "" {
		before, err := strconv.ParseUint(v, 10, 64)
		if err != nil || before == 0 {
			bad(c, "无效消息位置")
			return
		}
		db = db.Where("id < ?", before)
	}
	rows := []store.TicketMessage{}
	if err := db.Order("id DESC").Limit(51).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	more := len(rows) > 50
	if more {
		rows = rows[:50]
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	writeJSON(c, 200, gin.H{"ticket": ticket, "messages": rows, "has_more": more})
}
func (s *Server) mutateTicket(c *gin.Context, admin bool) {
	row, ok := s.ownedTicket(c, admin)
	if !ok {
		return
	}
	var input struct {
		Body      string `json:"body"`
		RequestID string `json:"request_id"`
	}
	if !bind(c, &input) {
		return
	}
	actor, version := uint64(0), int64(0)
	scope := fmt.Sprintf("ticket-action:%d", row.UserID)
	if admin {
		actor = adminFrom(c).ID
		scope = fmt.Sprintf("ticket-admin:%d", actor)
	} else {
		version = portalAccount(c).SessionVersion
	}
	if !s.portalLimit(c, scope, 30, 60) {
		return
	}
	if err := s.Store.UpdateTicket(c.Request.Context(), row.ID, row.UserID, version, actor, c.Param("action"), input.Body, input.RequestID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	s.ticketDetail(c, admin)
}
func (s *Server) listHelp(c *gin.Context, public bool) {
	page, size := pagination(c)
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.HelpArticle{})
	if public {
		db = db.Where("published = ?", true)
	}
	if v := c.Query("client_key"); v != "" {
		if public {
			db = db.Where("(client_key = ? OR client_key = '')", v)
		} else {
			db = db.Where("client_key = ?", v)
		}
	}
	if v := c.Query("platform"); v != "" && v != "all" {
		if !store.ValidPlatform(v) {
			bad(c, "未知平台")
			return
		}
		db = db.Where("(platform = ? OR platform = 'all')", v)
	}
	if v := strings.TrimSpace(c.Query("q")); v != "" {
		db = db.Where("(title LIKE ? OR body LIKE ?)", "%"+v+"%", "%"+v+"%")
	}
	var total int64
	rows := []store.HelpArticle{}
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if public {
		db = db.Omit("body")
	}
	if err := db.Order("sort_order ASC,id ASC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
func (s *Server) getHelp(c *gin.Context, public bool) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	db := s.Store.DB.WithContext(c.Request.Context()).Where("id = ?", id)
	if public {
		db = db.Where("published = ?", true)
	}
	var row store.HelpArticle
	if err := db.First(&row).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, row)
}
func resourceID(c *gin.Context) (uint64, bool) {
	if c.Request.Method == "POST" {
		return 0, true
	}
	return idFrom(c)
}
func (s *Server) saveHelp(c *gin.Context) {
	var in struct {
		Title     string `json:"title"`
		Category  string `json:"category"`
		ClientKey string `json:"client_key"`
		Platform  string `json:"platform"`
		Body      string `json:"body"`
		Published bool   `json:"published"`
		SortOrder int    `json:"sort_order"`
	}
	if !bind(c, &in) {
		return
	}
	id, ok := resourceID(c)
	if !ok {
		return
	}
	row := store.HelpArticle{ID: id, Title: in.Title, Category: in.Category, ClientKey: in.ClientKey, Platform: in.Platform, Body: in.Body, Published: in.Published, SortOrder: in.SortOrder}
	if err := s.Store.SaveHelp(c.Request.Context(), &row, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, row)
}
func (s *Server) listClientGuides(c *gin.Context, public bool) {
	rows := []store.ClientGuide{}
	db := s.Store.DB.WithContext(c.Request.Context())
	if public {
		db = db.Where("enabled = ?", true)
	}
	if err := db.Order("sort_order ASC,id ASC").Limit(100).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func (s *Server) saveClientGuide(c *gin.Context) {
	var in struct {
		ClientKey    string `json:"client_key"`
		Name         string `json:"name"`
		Platforms    string `json:"platforms"`
		Format       string `json:"format"`
		ImportScheme string `json:"import_scheme"`
		DownloadURL  string `json:"download_url"`
		Description  string `json:"description"`
		Enabled      bool   `json:"enabled"`
		SortOrder    int    `json:"sort_order"`
	}
	if !bind(c, &in) {
		return
	}
	id, ok := resourceID(c)
	if !ok {
		return
	}
	row := store.ClientGuide{ID: id, ClientKey: in.ClientKey, Name: in.Name, Platforms: in.Platforms, Format: in.Format, ImportScheme: in.ImportScheme, DownloadURL: in.DownloadURL, Description: in.Description, Enabled: in.Enabled, SortOrder: in.SortOrder}
	if err := s.Store.SaveClientGuide(c.Request.Context(), &row, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, row)
}
func (s *Server) listMaintenance(c *gin.Context) {
	page, size := pagination(c)
	rows := []store.MaintenanceNotice{}
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.MaintenanceNotice{})
	var total int64
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Order("starts_at DESC,id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
func (s *Server) saveMaintenance(c *gin.Context) {
	var in struct {
		Title    string     `json:"title"`
		Body     string     `json:"body"`
		NodeID   uint64     `json:"node_id"`
		StartsAt time.Time  `json:"starts_at"`
		EndsAt   *time.Time `json:"ends_at"`
		Enabled  bool       `json:"enabled"`
	}
	if !bind(c, &in) {
		return
	}
	id, ok := resourceID(c)
	if !ok {
		return
	}
	row := store.MaintenanceNotice{ID: id, Title: in.Title, Body: in.Body, NodeID: in.NodeID, StartsAt: in.StartsAt, EndsAt: in.EndsAt, Enabled: in.Enabled}
	if err := s.Store.SaveMaintenance(c.Request.Context(), &row, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, row)
}
