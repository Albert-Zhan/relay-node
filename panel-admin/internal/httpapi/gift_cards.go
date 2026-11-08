package httpapi

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
)

func (s *Server) registerGiftCardsAPI(admin, user *gin.RouterGroup) {
	admin.GET("/gift-card-batches", s.giftCardBatches)
	admin.POST("/gift-card-batches", s.generateGiftCards)
	admin.POST("/gift-card-batches/:id/disable", func(c *gin.Context) { s.disableGiftCards(c, true) })
	admin.GET("/gift-cards", s.giftCards)
	admin.POST("/gift-cards/:id/disable", func(c *gin.Context) { s.disableGiftCards(c, false) })
	user.POST("/gift-cards/redeem", s.redeemGiftCard)
	user.GET("/gift-cards", s.myGiftCards)
}

func (s *Server) generateGiftCards(c *gin.Context) {
	if !s.portalLimit(c, fmt.Sprintf("gift-generate:%d", adminFrom(c).ID), 5, 60) {
		return
	}
	var input store.GiftCardInput
	if !bind(c, &input) {
		return
	}
	result, err := s.Store.GenerateGiftCards(c.Request.Context(), input, adminFrom(c).ID, c.ClientIP(), time.Now().UTC())
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 201, result)
}

func (s *Server) giftCardBatches(c *gin.Context) {
	page, size := pagination(c)
	rows := []store.GiftCardBatch{}
	var total int64
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.GiftCardBatch{})
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		if len(q) > 100 {
			bad(c, "查询内容过长")
			return
		}
		db = db.Where("note LIKE ? OR request_id = ?", "%"+q+"%", q)
	}
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}

func (s *Server) giftCards(c *gin.Context) {
	page, size := pagination(c)
	rows := []store.GiftCard{}
	var total int64
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.GiftCard{})
	for _, field := range []struct{ query, column string }{{"batch_id", "batch_id"}, {"user_id", "redeemed_by"}} {
		if v := c.Query(field.query); v != "" {
			id, err := strconv.ParseUint(v, 10, 64)
			if err != nil || id == 0 {
				bad(c, "无效的批次或用户 ID")
				return
			}
			db = db.Where(field.column+" = ?", id)
		}
	}
	now := time.Now().UTC()
	switch c.Query("status") {
	case "":
	case "active":
		db = db.Where("status = 'active' AND (expires_at IS NULL OR expires_at > ?)", now)
	case "expired":
		db = db.Where("status = 'active' AND expires_at <= ?", now)
	case "redeemed", "disabled":
		db = db.Where("status = ?", c.Query("status"))
	default:
		bad(c, "无效的充值码状态")
		return
	}
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	for i := range rows {
		if rows[i].Status == "active" && rows[i].ExpiresAt != nil && !rows[i].ExpiresAt.After(now) {
			rows[i].Status = "expired"
		}
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}

func (s *Server) disableGiftCards(c *gin.Context, batch bool) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var input struct {
		Confirm bool   `json:"confirm"`
		Note    string `json:"note"`
	}
	if !bind(c, &input) {
		return
	}
	if !input.Confirm {
		bad(c, "请确认停用尚未兑换的充值码")
		return
	}
	if err := s.Store.DisableGiftCards(c.Request.Context(), id, batch, adminFrom(c).ID, input.Note, c.ClientIP(), time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}

func (s *Server) redeemGiftCard(c *gin.Context) {
	if !s.portalLimit(c, fmt.Sprintf("gift-redeem:%d", portalUser(c).ID), 10, 300) || !s.portalLimit(c, "gift-redeem-ip:"+secret.Hash(c.ClientIP()), 30, 300) {
		return
	}
	var input struct {
		Code string `json:"code"`
	}
	if !bind(c, &input) {
		return
	}
	result, err := s.Store.RedeemGiftCard(c.Request.Context(), portalUser(c).ID, portalAccount(c).SessionVersion, input.Code, c.ClientIP(), time.Now().UTC())
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, result)
}

func (s *Server) myGiftCards(c *gin.Context) {
	page, size := pagination(c)
	rows := []struct {
		ID         uint64     `json:"id"`
		CodeHint   string     `json:"code_hint"`
		Amount     int64      `json:"amount"`
		RedeemedAt *time.Time `json:"redeemed_at"`
	}{}
	var total int64
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.GiftCard{}).Where("redeemed_by = ? AND status = 'redeemed'", portalUser(c).ID)
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Select("id", "code_hint", "amount", "redeemed_at").Order("id DESC").Offset((page - 1) * size).Limit(size).Scan(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size})
}
