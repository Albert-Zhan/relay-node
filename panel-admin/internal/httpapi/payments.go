package httpapi

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/skip2/go-qrcode"
	"gorm.io/gorm"
)

func (s *Server) paymentCapabilities(c *gin.Context) {
	items := []gin.H{}
	for _, id := range []string{"alipay", "cryptomus"} {
		if s.Payments.Gateways[id] != nil {
			items = append(items, gin.H{"id": id, "name": store.PaymentLabel(id)})
		}
	}
	policy, err := s.Store.RegistrationPolicy(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"captcha": gin.H{"enabled": policy.CaptchaEnabled, "available": s.Captcha != nil, "site_key": s.Config.Captcha.SiteKey}, "gateways": items, "mail_enabled": s.Mail != nil, "registration_verification": s.Mail != nil, "telegram_enabled": s.Messages.Enabled(), "telegram_login_enabled": s.Messages.Enabled()})
}
func (s *Server) paymentAction(c *gin.Context, orderID uint64) bool {
	action := c.Param("action")
	if action != "checkout" && action != "query-payment" {
		return false
	}
	userID := portalUser(c).ID
	if !s.portalLimit(c, fmt.Sprintf("payment-action:%d", userID), 10, 60) {
		return true
	}
	if action == "checkout" {
		var input struct {
			Provider  string `json:"provider"`
			UseWallet bool   `json:"use_wallet"`
		}
		if !bind(c, &input) {
			return true
		}
		gateway := s.Payments.Gateways[input.Provider]
		if gateway == nil {
			bad(c, "该支付网关未启用")
			return true
		}
		attempt, err := s.Store.BeginPaymentWithWallet(c.Request.Context(), userID, orderID, portalAccount(c).SessionVersion, input.Provider, input.UseWallet, time.Now().UTC())
		if err != nil {
			commerceFail(c, err)
			return true
		}
		if attempt.Checkout == "" {
			result, err := gateway.Create(c.Request.Context(), payments.Invoice{Number: attempt.Number, Amount: attempt.Amount, Subject: "订单 " + attempt.Number, NotifyURL: s.Config.PublicURL + "/api/payment/" + attempt.Provider + "/notify", ReturnURL: s.Config.PublicURL + "/user#/orders", ExpiresAt: attempt.ExpiresAt})
			if err == nil {
				err = s.Store.RecordPayment(c.Request.Context(), attempt.ID, result, "create", time.Now().UTC())
			}
			if err != nil {
				s.Store.PaymentQueryFailed(c.Request.Context(), attempt.ID)
				writeJSON(c, 502, gin.H{"error": payments.ErrProvider.Error()})
				return true
			}
		}
	} else {
		var input struct {
			ID uint64 `json:"payment_id"`
		}
		if !bind(c, &input) {
			return true
		}
		var attempt store.PaymentAttempt
		if err := s.Store.DB.WithContext(c.Request.Context()).First(&attempt, "id = ? AND order_id = ? AND user_id = ?", input.ID, orderID, userID).Error; err != nil {
			fail(c, err)
			return true
		}
		if err := s.Payments.Query(c.Request.Context(), attempt, "user"); err != nil {
			writeJSON(c, 502, gin.H{"error": payments.ErrProvider.Error()})
			return true
		}
	}
	s.orderPayments(c, orderID, userID)
	return true
}
func (s *Server) orderPayments(c *gin.Context, orderID, userID uint64) {
	var order store.CommerceOrder
	q := s.Store.DB.WithContext(c.Request.Context()).Where("id = ?", orderID)
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if err := q.First(&order).Error; err != nil {
		fail(c, err)
		return
	}
	rows := []store.PaymentAttempt{}
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("order_id = ?", orderID).Order("id DESC").Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"order": order, "items": rows})
}
func (s *Server) paymentNotify(c *gin.Context) {
	gateway := s.Payments.Gateways[c.Param("provider")]
	if gateway == nil {
		c.Status(404)
		return
	}
	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.Status(400)
		return
	}
	number, err := gateway.Verify(raw, c.ContentType())
	if err != nil || len(number) != 32 {
		c.String(400, "invalid")
		return
	}
	var attempt store.PaymentAttempt
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&attempt, "number = ? AND provider = ?", number, c.Param("provider")).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.Status(404)
		} else {
			c.Status(503)
		}
		return
	}
	if !s.portalLimit(c, "payment-notify:"+attempt.Number, 12, 60) {
		return
	}
	if err := s.Payments.Query(c.Request.Context(), attempt, "callback"); err != nil {
		c.String(503, "retry")
		return
	}
	if attempt.Provider == "alipay" {
		c.String(200, "success")
	} else {
		writeJSON(c, 200, gin.H{"state": 0})
	}
}
func (s *Server) paymentQR(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var attempt store.PaymentAttempt
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&attempt, "id = ? AND user_id = ?", id, portalUser(c).ID).Error; err != nil {
		fail(c, err)
		return
	}
	if attempt.Provider != "alipay" || attempt.Checkout == "" || !attempt.ExpiresAt.After(time.Now()) {
		bad(c, "二维码不存在或已过期")
		return
	}
	png, err := qrcode.Encode(attempt.Checkout, qrcode.Medium, 320)
	if err != nil {
		bad(c, "二维码无法生成")
		return
	}
	c.Data(200, "image/png", png)
}
func (s *Server) adminPayments(c *gin.Context) {
	page, size := pagination(c)
	db := s.Store.DB.WithContext(c.Request.Context()).Model(&store.PaymentAttempt{})
	for _, key := range []string{"status", "provider", "order_id", "user_id"} {
		if v := c.Query(key); v != "" {
			db = db.Where(key+" = ?", v)
		}
	}
	var total int64
	rows := []store.PaymentAttempt{}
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
func (s *Server) adminQueryPayment(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var attempt store.PaymentAttempt
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&attempt, id).Error; err != nil {
		fail(c, err)
		return
	}
	if !s.portalLimit(c, fmt.Sprintf("payment-admin:%d", adminFrom(c).ID), 20, 60) {
		return
	}
	if err := s.Payments.Query(c.Request.Context(), attempt, "admin"); err != nil {
		writeJSON(c, 502, gin.H{"error": payments.ErrProvider.Error()})
		return
	}
	if err := store.AuditTx(s.Store.DB.WithContext(c.Request.Context()), adminFrom(c).ID, "payment.query", fmt.Sprint(id), c.ClientIP()); err != nil {
		fail(c, err)
		return
	}
	events, err := s.Store.PaymentEvents(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true, "events": events})
}

func (s *Server) adminRetryPaymentDelivery(c *gin.Context) {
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
		bad(c, "请确认按原收款重试交付")
		return
	}
	var attempt store.PaymentAttempt
	if err := s.Store.DB.WithContext(c.Request.Context()).First(&attempt, id).Error; err != nil {
		fail(c, err)
		return
	}
	gateway := s.Payments.Gateways[attempt.Provider]
	if gateway == nil {
		bad(c, "原支付网关尚未配置")
		return
	}
	result, err := gateway.Query(c.Request.Context(), attempt.Number)
	if err != nil {
		writeJSON(c, 502, gin.H{"error": "网关核对暂时失败，请稍后重试"})
		return
	}
	if err = s.Store.RecordPayment(c.Request.Context(), id, result, "admin", time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	if err = s.Store.RetryPaymentDelivery(c.Request.Context(), id, adminFrom(c).ID, result, input.Note, c.ClientIP(), time.Now().UTC()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
