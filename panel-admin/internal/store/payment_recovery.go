package store

import (
	"context"
	"fmt"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
)

// RetryPaymentDelivery uses the original verified receipt. It neither creates a
// new receipt nor records a second manual cash payment.
func (s *Store) RetryPaymentDelivery(ctx context.Context, id, actor uint64, verified payments.Result, note, ip string, now time.Time) error {
	note = strings.TrimSpace(note)
	if actor == 0 || note == "" || !validText(note, 500) {
		return commerceError("请填写核对原收款的说明")
	}
	var ref PaymentAttempt
	if err := s.DB.WithContext(ctx).First(&ref, id).Error; err != nil {
		return err
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, ref.UserID, 0); err != nil {
			return err
		}
		var attempt PaymentAttempt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&attempt, id).Error; err != nil {
			return err
		}
		var order CommerceOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, attempt.OrderID).Error; err != nil {
			return err
		}
		if !verified.Paid || !verified.Final || verified.ID == "" || verified.ID != attempt.ProviderID || verified.Number != attempt.Number || verified.Amount != attempt.Amount || verified.Currency != attempt.Currency || attempt.PaidAt == nil {
			return commerceError("原网关收款尚未核实，不能重试交付")
		}
		var receipt PaymentReceipt
		if err := tx.First(&receipt, "attempt_id=? AND provider=? AND transaction_id=? AND amount=?", id, attempt.Provider, verified.ID, attempt.Amount).Error; err != nil {
			return err
		}
		if order.PaidAt != nil {
			if attempt.Status == "paid" {
				return nil
			}
			return commerceError("订单已经交付，请核对是否重复付款")
		}
		if order.Status != "pending" || !order.CreatedAt.Add(24*time.Hour).After(now) || attempt.Status != "review" {
			return commerceError("只能重试未取消、未超时且已确认到账的待核对订单")
		}
		if attempt.Amount+attempt.WalletAmount != order.Amount {
			return commerceError("原付款方案与订单金额不一致")
		}
		if order.WalletReserved == 0 && attempt.WalletAmount > 0 {
			if err := walletChange(tx, order.UserID, -attempt.WalletAmount, fmt.Sprintf("reconcile-reserve:%d", id), "核对组合支付余额 "+order.Number, actor); err != nil {
				return err
			}
			order.WalletReserved = attempt.WalletAmount
			if err := tx.Model(&order).Update("wallet_reserved", order.WalletReserved).Error; err != nil {
				return err
			}
		}
		if order.WalletReserved != attempt.WalletAmount {
			return commerceError("原支付余额部分不一致，请人工核对")
		}
		if _, err := payOrderTx(tx, order.UserID, order.ID, 0, 0, "核对原收款后重试交付："+note, "admin", attempt.Provider, now); err != nil {
			return err
		}
		if err := tx.Model(&attempt).Updates(map[string]any{"status": "paid", "issue": "", "provider_status": verified.Status, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Create(&PaymentEvent{AttemptID: id, Source: "admin", Status: verified.Status, Outcome: "delivery_retried", CreatedAt: now}).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "payment.retry_delivery", fmt.Sprint(id), ip)
	})
}
