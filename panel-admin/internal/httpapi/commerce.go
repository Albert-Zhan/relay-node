package httpapi

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (s *Server) registerCommerceAPI(admin, user *gin.RouterGroup) {
	s.registerGiftCardsAPI(admin, user)
	s.Router.GET("/api/public/products", func(c *gin.Context) { s.commerceProducts(c, true) })
	user.GET("/products", func(c *gin.Context) { s.commerceProducts(c, true) })
	user.GET("/billing", func(c *gin.Context) { s.billing(c, portalUser(c).ID) })
	user.GET("/orders", func(c *gin.Context) { s.commerceOrders(c, portalUser(c).ID) })
	user.POST("/orders", s.createCommerceOrder)
	user.POST("/orders/:id/:action", func(c *gin.Context) { s.commerceOrderAction(c, false) })
	admin.GET("/products", func(c *gin.Context) { s.commerceProducts(c, false) })
	admin.POST("/products", s.saveCommerceProduct)
	admin.PUT("/products/:id", s.saveCommerceProduct)
	admin.GET("/coupons", s.commerceCoupons)
	admin.POST("/coupons", s.saveCommerceCoupon)
	admin.PUT("/coupons/:id", s.saveCommerceCoupon)
	admin.GET("/orders", func(c *gin.Context) { s.commerceOrders(c, 0) })
	admin.POST("/orders/:id/:action", func(c *gin.Context) { s.commerceOrderAction(c, true) })
	admin.GET("/users/:id/billing", func(c *gin.Context) {
		id, ok := idFrom(c)
		if ok {
			s.billing(c, id)
		}
	})
	admin.POST("/users/:id/wallet", s.adjustCommerceWallet)
}
func commerceFail(c *gin.Context, err error) {
	var business *store.CommerceError
	if errors.As(err, &business) {
		writeJSON(c, 409, gin.H{"error": business.Message})
		return
	}
	if errors.Is(err, store.ErrPortalPassword) {
		abortJSON(c, 401, gin.H{"error": "登录已失效"})
		return
	}
	fail(c, err)
}
func (s *Server) commerceProducts(c *gin.Context, public bool) {
	rows, err := s.Store.Products(c.Request.Context(), public)
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows, "currency": "CNY"})
}
func (s *Server) saveCommerceProduct(c *gin.Context) {
	var input struct {
		Name            string   `json:"name"`
		Description     string   `json:"description"`
		Kind            string   `json:"kind"`
		Enabled         bool     `json:"enabled"`
		SortOrder       int      `json:"sort_order"`
		Quota           int64    `json:"quota"`
		SpeedLimit      float64  `json:"speed_limit"`
		IPLimit         int      `json:"ip_limit"`
		NodeIDs         []uint64 `json:"node_ids"`
		TargetProductID uint64   `json:"target_product_id"`
		ResetUnit       string   `json:"reset_unit"`
		ResetEvery      int      `json:"reset_every"`
		Stock           int64    `json:"stock"`
		PerUserLimit    int      `json:"per_user_limit"`
		NewUserOnly     bool     `json:"new_user_only"`
		Prices          []struct {
			ID     uint64 `json:"id"`
			Label  string `json:"label"`
			Amount int64  `json:"amount"`
			Months int    `json:"months"`
			Days   int    `json:"days"`
		} `json:"prices"`
	}
	if !bind(c, &input) {
		return
	}
	p := store.Product{Name: input.Name, Description: input.Description, Kind: input.Kind, Enabled: input.Enabled, SortOrder: input.SortOrder, Quota: input.Quota, SpeedLimit: input.SpeedLimit, IPLimit: input.IPLimit, NodeIDs: input.NodeIDs, TargetProductID: input.TargetProductID, ResetUnit: input.ResetUnit, ResetEvery: input.ResetEvery, Stock: input.Stock, PerUserLimit: input.PerUserLimit, NewUserOnly: input.NewUserOnly}
	if c.Param("id") != "" {
		id, ok := idFrom(c)
		if !ok {
			return
		}
		p.ID = id
	}
	for _, v := range input.Prices {
		p.Prices = append(p.Prices, store.ProductPrice{ID: v.ID, Label: v.Label, Amount: v.Amount, Months: v.Months, Days: v.Days})
	}
	if err := s.Store.SaveProduct(c.Request.Context(), &p, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, p)
}
func (s *Server) commerceCoupons(c *gin.Context) {
	rows := []store.Coupon{}
	page, size := pagination(c)
	var total int64
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.Coupon{})
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		db = db.Where("code LIKE ?", "%"+q+"%")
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
func (s *Server) saveCommerceCoupon(c *gin.Context) {
	var input struct {
		Code         string     `json:"code"`
		Kind         string     `json:"kind"`
		Value        int64      `json:"value"`
		Enabled      bool       `json:"enabled"`
		ProductID    uint64     `json:"product_id"`
		MinAmount    int64      `json:"min_amount"`
		MaxUses      int64      `json:"max_uses"`
		PerUserLimit int        `json:"per_user_limit"`
		ExpiresAt    *time.Time `json:"expires_at"`
	}
	if !bind(c, &input) {
		return
	}
	coupon := store.Coupon{Code: input.Code, Kind: input.Kind, Value: input.Value, Enabled: input.Enabled, ProductID: input.ProductID, MinAmount: input.MinAmount, MaxUses: input.MaxUses, PerUserLimit: input.PerUserLimit, ExpiresAt: input.ExpiresAt}
	if c.Param("id") != "" {
		id, ok := idFrom(c)
		if !ok {
			return
		}
		coupon.ID = id
	}
	if err := s.Store.SaveCoupon(c.Request.Context(), &coupon, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, coupon)
}
func (s *Server) commerceOrders(c *gin.Context, userID uint64) {
	page, size := pagination(c)
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.CommerceOrder{})
	if userID > 0 {
		db = db.Where("user_id = ?", userID)
	} else if v := c.Query("user_id"); v != "" {
		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil || id == 0 {
			bad(c, "无效用户 ID")
			return
		}
		db = db.Where("user_id = ?", id)
	}
	if status := c.Query("status"); status != "" {
		db = db.Where("status = ?", status)
	}
	var total int64
	rows := []store.CommerceOrder{}
	if err := db.Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	for i := range rows {
		if rows[i].Kind != "topup" {
			var detail store.OrderSnapshot
			if err := json.Unmarshal([]byte(rows[i].Snapshot), &detail); err != nil {
				fail(c, err)
				return
			}
			detail.Product.NodeIDs = nil
			rows[i].Detail = &detail
		}
	}
	writeJSON(c, 200, gin.H{"items": rows, "total": total, "page": page, "page_size": size, "currency": "CNY"})
}
func (s *Server) createCommerceOrder(c *gin.Context) {
	if !s.portalLimit(c, fmt.Sprintf("order-create:%d", portalUser(c).ID), 20, 60) {
		return
	}
	var input store.OrderInput
	if !bind(c, &input) {
		return
	}
	order, err := s.Store.CreateOrder(c.Request.Context(), portalUser(c).ID, portalAccount(c).SessionVersion, input, c.ClientIP(), time.Now().UTC())
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, http.StatusCreated, order)
}
func (s *Server) commerceOrderAction(c *gin.Context, admin bool) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var userID, actor uint64
	var version int64
	note := ""
	if admin {
		var order store.CommerceOrder
		if err := s.Store.DB.WithContext(c.Request.Context()).Select("user_id").First(&order, id).Error; err != nil {
			fail(c, err)
			return
		}
		userID, actor = order.UserID, adminFrom(c).ID
	} else {
		userID, version = portalUser(c).ID, portalAccount(c).SessionVersion
		if !s.portalLimit(c, fmt.Sprintf("order-action:%d", userID), 30, 60) {
			return
		}
	}
	action := c.Param("action")
	if !admin && s.paymentAction(c, id) {
		return
	}
	if action == "pay" && admin {
		var input struct {
			Note string `json:"note"`
		}
		if !bind(c, &input) {
			return
		}
		note = input.Note
	}
	if action == "pay" {
		order, err := s.Store.PayOrder(c.Request.Context(), userID, id, version, actor, note, c.ClientIP(), time.Now().UTC())
		if err != nil {
			commerceFail(c, err)
			return
		}
		writeJSON(c, 200, order)
		return
	}
	if action != "cancel" && action != "activate" && action != "refund" {
		bad(c, "不支持的订单操作")
		return
	}
	if action == "activate" {
		var input struct {
			Confirm bool `json:"confirm"`
		}
		if !bind(c, &input) {
			return
		}
		if !input.Confirm {
			bad(c, "请确认立即切换将终止当前套餐的剩余权益")
			return
		}
	}
	if err := s.Store.ChangeOrder(c.Request.Context(), userID, id, version, actor, action, c.ClientIP(), time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) billing(c *gin.Context, id uint64) {
	db := s.Store.DB.WithContext(c.Request.Context())
	var user store.User
	if err := db.Select("id", "expires_at", "enabled").First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		fail(c, err)
		return
	}
	wallet := store.Wallet{UserID: id}
	if err := db.First(&wallet, "user_id = ?", id).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, err)
		return
	}
	var service *store.UserService
	var row store.UserService
	if err := db.First(&row, "user_id = ?", id).Error; err == nil {
		service = &row
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		fail(c, err)
		return
	}
	page, size := pagination(c)
	var total int64
	entries := []store.WalletEntry{}
	cycles := []store.ServiceCycle{}
	var queued int64
	if err := db.Model(&store.WalletEntry{}).Where("user_id = ?", id).Count(&total).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Where("user_id = ?", id).Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&entries).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Where("user_id = ?", id).Order("id DESC").Limit(20).Find(&cycles).Error; err != nil {
		fail(c, err)
		return
	}
	if err := db.Model(&store.CommerceOrder{}).Where("user_id = ? AND status = ?", id, "queued").Count(&queued).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"currency": "CNY", "wallet": wallet, "service": service, "queued": queued, "expires_at": user.ExpiresAt, "enabled": user.Enabled, "entries": entries, "cycles": cycles, "total": total, "page": page, "page_size": size})
}
func (s *Server) adjustCommerceWallet(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var input struct {
		Amount    int64  `json:"amount"`
		Note      string `json:"note"`
		RequestID string `json:"request_id"`
	}
	if !bind(c, &input) {
		return
	}
	if err := s.Store.AdjustWallet(c.Request.Context(), id, input.Amount, input.Note, input.RequestID, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	s.billing(c, id)
}
