package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
)

type PaymentAttempt struct {
	WalletAmount   int64      `json:"wallet_amount"`
	ID             uint64     `json:"id"`
	Number         string     `json:"number"`
	OrderID        uint64     `json:"order_id"`
	UserID         uint64     `json:"user_id"`
	Provider       string     `json:"provider"`
	Amount         int64      `json:"amount"`
	Currency       string     `json:"currency"`
	Status         string     `json:"status"`
	ProviderID     string     `json:"provider_id"`
	Checkout       string     `json:"checkout"`
	ProviderStatus string     `json:"provider_status"`
	Issue          string     `json:"issue"`
	PaidAt         *time.Time `json:"paid_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	NextCheckAt    time.Time  `json:"next_check_at"`
	CheckCount     int        `json:"check_count"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}
type PaymentEvent struct {
	ID        uint64    `json:"id"`
	AttemptID uint64    `json:"attempt_id"`
	Source    string    `json:"source"`
	Status    string    `json:"status"`
	Outcome   string    `json:"outcome"`
	CreatedAt time.Time `json:"created_at"`
}
type PaymentReceipt struct {
	ID, AttemptID           uint64
	Provider, TransactionID string
	Amount                  int64
	Currency                string
	CreatedAt               time.Time
}

func (s *Store) BeginPayment(ctx context.Context, userID, orderID uint64, version int64, provider string, now time.Time) (PaymentAttempt, error) {
	return s.BeginPaymentWithWallet(ctx, userID, orderID, version, provider, false, now)
}
func (s *Store) BeginPaymentWithWallet(ctx context.Context, userID, orderID uint64, version int64, provider string, useWallet bool, now time.Time) (PaymentAttempt, error) {
	var result PaymentAttempt
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, userID, version); err != nil {
			return err
		}
		var order CommerceOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ? AND user_id = ?", orderID, userID).Error; err != nil {
			return err
		}
		if order.Status != "pending" || order.PaidAt != nil || order.Amount <= 0 || !order.CreatedAt.Add(24*time.Hour).After(now) {
			return commerceError("订单不可支付，请刷新订单")
		}
		mode := "gateway"
		if useWallet && order.Kind != "topup" {
			mode = "mixed"
		}
		if order.CheckoutMode != "" && order.CheckoutMode != mode {
			return commerceError("此订单支付方案已确定，变更余额抵扣方式需取消后重新下单")
		}
		var paidAttempts int64
		if err := tx.Model(&PaymentAttempt{}).Where("order_id=? AND paid_at IS NOT NULL", orderID).Count(&paidAttempts).Error; err != nil {
			return err
		}
		if paidAttempts > 0 {
			return commerceError("此订单已收到付款，正在核对，请勿重复支付")
		}
		if order.CheckoutMode == "" {
			if mode == "mixed" {
				var wallet Wallet
				err := tx.First(&wallet, "user_id=?", userID).Error
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				amount := min(wallet.Balance, order.Amount)
				if amount == order.Amount {
					return commerceError("余额已足够，请直接使用余额支付")
				}
				if amount > 0 {
					if err := walletChange(tx, userID, -amount, fmt.Sprintf("reserve:%d", orderID), "组合支付预付余额 "+order.Number, 0); err != nil {
						return err
					}
					order.WalletReserved = amount
				}
			}
			order.CheckoutMode = mode
			if err := tx.Model(&order).Updates(map[string]any{"checkout_mode": mode, "wallet_reserved": order.WalletReserved}).Error; err != nil {
				return err
			}
		}
		err := tx.First(&result, "order_id = ? AND provider = ?", orderID, provider).Error
		if err == nil {
			if result.Status == "closed" || result.PaidAt != nil || !result.ExpiresAt.After(now) {
				return commerceError("支付单已过期，请取消原订单后重新下单")
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		result = PaymentAttempt{Number: secret.Token()[:32], OrderID: orderID, UserID: userID, Provider: provider, Amount: order.Amount - order.WalletReserved, WalletAmount: order.WalletReserved, Currency: "CNY", Status: "pending", ExpiresAt: now.Add(30 * time.Minute), NextCheckAt: now.Add(30 * time.Second), CreatedAt: now, UpdatedAt: now}
		return tx.Create(&result).Error
	})
	return result, err
}
func (s *Store) RecordPayment(ctx context.Context, id uint64, result payments.Result, source string, now time.Time) error {
	var ref PaymentAttempt
	if err := s.DB.WithContext(ctx).First(&ref, id).Error; err != nil {
		return err
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		// Match all other commerce writes: user -> attempt -> order -> inventory.
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, ref.UserID).Error; err != nil {
			return err
		}
		var attempt PaymentAttempt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&attempt, id).Error; err != nil {
			return err
		}
		previousStatus, previousProvider, previousIssue := attempt.Status, attempt.ProviderStatus, attempt.Issue
		if result.Number != attempt.Number || result.Currency != attempt.Currency || result.Amount != attempt.Amount || (attempt.ProviderID != "" && result.ID != "" && result.ID != attempt.ProviderID) || (result.Paid && result.ID == "") {
			attempt.Status, attempt.Issue, attempt.UpdatedAt = "review", "网关订单、金额、币种或交易编号核对失败", now
			if err := tx.Save(&attempt).Error; err != nil {
				return err
			}
			if previousStatus == attempt.Status && previousIssue == attempt.Issue {
				return nil
			}
			return tx.Create(&PaymentEvent{AttemptID: id, Source: source, Status: result.Status, Outcome: "binding_rejected", CreatedAt: now}).Error
		}
		if attempt.PaidAt != nil {
			if result.Status == "refund_paid" || result.Status == "refund_process" || result.Status == "refund_fail" || result.Status == "TRADE_CLOSED" || result.Status == "locked" {
				attempt.Status, attempt.Issue, attempt.ProviderStatus = "review", "付款后出现退款/关闭/风控状态，请核对网关与已交付权益", result.Status
				if err := tx.Save(&attempt).Error; err != nil {
					return err
				}
				if previousStatus == attempt.Status && previousProvider == attempt.ProviderStatus && previousIssue == attempt.Issue {
					return nil
				}
				return tx.Create(&PaymentEvent{AttemptID: id, Source: source, Status: result.Status, Outcome: "review", CreatedAt: now}).Error
			}
			return nil
		} // A delayed waiting notification cannot undo a receipt.
		if result.ID != "" {
			attempt.ProviderID = result.ID
		}
		if result.Checkout != "" {
			attempt.Checkout = result.Checkout
		}
		attempt.ProviderStatus, attempt.UpdatedAt = result.Status, now
		if result.Paid {
			if result.ID == "" {
				return commerceError("网关未返回交易编号")
			}
			receipt := PaymentReceipt{AttemptID: id, Provider: attempt.Provider, TransactionID: result.ID, Amount: attempt.Amount, Currency: attempt.Currency, CreatedAt: now}
			if err := tx.Create(&receipt).Error; err != nil {
				return err
			}
			attempt.PaidAt, attempt.Status, attempt.Issue = &now, "paid", ""
			var order CommerceOrder
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, attempt.OrderID).Error; err != nil {
				return err
			}
			var account PortalAccount
			accountErr := tx.First(&account, "user_id = ?", attempt.UserID).Error
			if accountErr != nil && !errors.Is(accountErr, gorm.ErrRecordNotFound) {
				return accountErr
			}
			if order.PaidAt != nil || (order.CheckoutMode == "mixed" && (order.WalletReserved != attempt.WalletAmount || attempt.Amount+order.WalletReserved != order.Amount)) || user.DeletedAt != nil || accountErr != nil || account.Disabled {
				if order.PaidAt == nil {
					if err := releaseOrderReservation(tx, &order); err != nil {
						return err
					}
				}
				attempt.Status, attempt.Issue = "review", "订单已通过其他支付完成，请核对重复付款"
				if user.DeletedAt != nil || accountErr != nil || account.Disabled {
					attempt.Issue = "账户已删除或停用，款项已记录，请联系管理员核对"
				}
			} else {
				if err := tx.SavePoint("fulfill").Error; err != nil {
					return err
				}
				_, err := payOrderTx(tx, attempt.UserID, attempt.OrderID, 0, 0, "网关交易 "+result.ID, "gateway", attempt.Provider, now)
				if err != nil {
					var business *CommerceError
					if !errors.As(err, &business) {
						return err
					}
					if err = tx.RollbackTo("fulfill").Error; err != nil {
						return err
					}
					if err = releaseOrderReservation(tx, &order); err != nil {
						return err
					}
					attempt.Status, attempt.Issue = "review", "已到账但订单无法交付，请核对商品状态或取消记录"
				}
			}
		} else if result.Final && (result.Status == "cancel" || result.Status == "TRADE_CLOSED") {
			attempt.Status, attempt.Issue = "closed", "付款单已关闭，未确认到账"
		} else if result.Final || result.Status == "wrong_amount" || result.Status == "locked" || result.Status == "refund_paid" || result.Status == "refund_process" || result.Status == "refund_fail" {
			attempt.Status = "review"
			attempt.Issue = "网关付款未完成或存在金额/风控/退款异常，请查单核对"
		} else {
			attempt.Status = "pending"
			attempt.Issue = ""
		}
		if err := tx.Save(&attempt).Error; err != nil {
			return err
		}
		if previousStatus == attempt.Status && previousProvider == attempt.ProviderStatus && previousIssue == attempt.Issue {
			return nil
		}
		return tx.Create(&PaymentEvent{AttemptID: id, Source: source, Status: result.Status, Outcome: attempt.Status, CreatedAt: now}).Error
	})
}

// Claiming the schedule before network I/O prevents duplicate work on multiple
// instances, while callbacks remain independent of the worker lease.
func (s *Store) ClaimPaymentQuery(ctx context.Context, id uint64, now time.Time, force bool) (bool, error) {
	q := s.DB.WithContext(ctx).Model(&PaymentAttempt{}).Where("id = ?", id)
	if !force {
		q = q.Where("next_check_at <= ?", now)
	}
	r := q.Updates(map[string]any{"next_check_at": now.Add(2 * time.Minute), "check_count": gorm.Expr("check_count + 1")})
	return r.RowsAffected == 1, r.Error
}
func (s *Store) PaymentQueryFailed(ctx context.Context, id uint64) error {
	return s.DB.WithContext(ctx).Model(&PaymentAttempt{}).Where("id = ? AND paid_at IS NULL", id).Update("issue", "查单暂时失败，系统将重试；请勿重复付款").Error
}
func (s *Store) PaymentEvents(ctx context.Context, id uint64) ([]PaymentEvent, error) {
	rows := []PaymentEvent{}
	err := s.DB.WithContext(ctx).Where("attempt_id = ?", id).Order("id DESC").Limit(50).Find(&rows).Error
	return rows, err
}
func PaymentLabel(provider string) string {
	if strings.HasSuffix(provider, "+wallet") {
		return PaymentLabel(strings.TrimSuffix(provider, "+wallet")) + " + 余额"
	}
	if provider == "alipay" {
		return "支付宝当面付"
	}
	if provider == "cryptomus" {
		return "Cryptomus"
	}
	return fmt.Sprint(provider)
}
