package httpapi

import (
	"encoding/csv"
	"fmt"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

func (s *Server) registerOperationsAPI(admin *gin.RouterGroup) {
	admin.GET("/operations/settings", s.operationsSettings)
	admin.PUT("/operations/settings", s.saveOperationsSettings)
	admin.GET("/operations/events", s.operationEvents)
	admin.GET("/finance", s.finance)
	admin.GET("/finance/export", s.financeCSV)
	admin.GET("/nodes/:id/traffic-cycles", s.nodeTrafficCycles)
}
func (s *Server) operationsSettings(c *gin.Context) {
	p, err := s.Store.OperationsPolicy(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"settings": p, "email_recipients": s.Config.OperationsEmails, "mail_enabled": s.Mail != nil, "telegram_enabled": s.Messages.Enabled()})
}
func (s *Server) saveOperationsSettings(c *gin.Context) {
	var p store.OperationsSettings
	if !bind(c, &p) {
		return
	}
	hasMail := s.Mail != nil && len(s.Config.OperationsEmails) > 0
	if p.AlertsEnabled && !hasMail && len(p.NodeGroupIDs) == 0 {
		bad(c, "请配置运营邮件收件人或选择节点告警群")
		return
	}
	if (p.DailyFinance || p.WeeklyFinance || p.MonthlyFinance) && !hasMail && len(p.FinanceGroupIDs) == 0 {
		bad(c, "请配置运营邮件收件人或选择财务报告群")
		return
	}
	if !s.Messages.Enabled() && (len(p.NodeGroupIDs) > 0 || len(p.FinanceGroupIDs) > 0) {
		bad(c, "Telegram 尚未配置")
		return
	}
	if err := s.Store.SaveOperationsPolicy(c.Request.Context(), p, adminFrom(c).ID, c.ClientIP()); err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"ok": true})
}
func (s *Server) operationEvents(c *gin.Context) {
	var rows []store.OperationEvent
	page, size := pagination(c)
	if err := s.Store.DB.WithContext(c.Request.Context()).Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
func financeDates(c *gin.Context) (string, string) {
	now := time.Now().UTC()
	return c.DefaultQuery("from", time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")), c.DefaultQuery("to", now.Format("2006-01-02"))
}
func (s *Server) finance(c *gin.Context) {
	from, to := financeDates(c)
	r, err := s.Store.Finance(c.Request.Context(), from, to)
	if err != nil {
		commerceFail(c, err)
		return
	}
	writeJSON(c, 200, r)
}
func (s *Server) financeCSV(c *gin.Context) {
	from, to := financeDates(c)
	r, err := s.Store.Finance(c.Request.Context(), from, to)
	if err != nil {
		commerceFail(c, err)
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="finance-%s-%s.csv"`, r.From, r.To))
	c.Writer.Write([]byte{0xef, 0xbb, 0xbf})
	writer := csv.NewWriter(c.Writer)
	writer.Write([]string{"UTC日期", "网关确认收款(元)", "人工确认收款(元)", "商品支付总额(元)", "商品订单数", "其中余额支付(元)", "充值订单(元)", "退款至余额(元)", "充值码兑换(元)"})
	for _, d := range r.Days {
		v := []string{d.Day}
		for _, n := range []int64{d.ExternalReceipts, d.ManualReceipts, d.ProductPayments} {
			v = append(v, fmt.Sprintf("%d.%02d", n/100, n%100))
		}
		v = append(v, strconv.FormatInt(d.ProductOrders, 10))
		for _, n := range []int64{d.WalletPayments, d.Topups, d.WalletRefunds, d.GiftRedemptions} {
			v = append(v, fmt.Sprintf("%d.%02d", n/100, n%100))
		}
		writer.Write(v)
	}
	writer.Flush()
}
func (s *Server) nodeTrafficCycles(c *gin.Context) {
	id, ok := idFrom(c)
	if !ok {
		return
	}
	var rows []store.NodeTrafficCycle
	page, size := pagination(c)
	if err := s.Store.DB.WithContext(c.Request.Context()).Where("node_id=?", id).Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		fail(c, err)
		return
	}
	writeJSON(c, 200, gin.H{"items": rows})
}
