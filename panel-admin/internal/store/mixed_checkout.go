package store

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func releaseOrderReservation(tx *gorm.DB, o *CommerceOrder) error {
	if o.WalletReserved <= 0 {
		return nil
	}
	amount := o.WalletReserved
	if err := walletChange(tx, o.UserID, amount, fmt.Sprintf("reserve-release:%d", o.ID), "组合支付预付余额退回 "+o.Number, 0); err != nil {
		return err
	}
	o.WalletReserved = 0
	return tx.Model(o).Update("wallet_reserved", 0).Error
}
func (s *Store) ExpirePendingOrders(ctx context.Context, now time.Time) error {
	var candidates []CommerceOrder
	if err := s.DB.WithContext(ctx).Select("id", "user_id").Where(`status='pending' AND (created_at<=? OR (checkout_mode='mixed' AND EXISTS(SELECT 1 FROM payment_attempts p WHERE p.order_id=commerce_orders.id) AND NOT EXISTS(SELECT 1 FROM payment_attempts p WHERE p.order_id=commerce_orders.id AND (p.paid_at IS NOT NULL OR (p.status='pending' AND p.expires_at>?)))))`, now.Add(-24*time.Hour), now).Order("id").Limit(1000).Find(&candidates).Error; err != nil {
		return err
	}
	for _, ref := range candidates {
		if err := s.commerceTx(ctx, func(tx *gorm.DB) error {
			// Expiry must also work for deleted or disabled accounts so their held money is released.
			var user User
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, ref.UserID).Error; err != nil {
				return err
			}
			var o CommerceOrder
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&o, ref.ID).Error; err != nil {
				return err
			}
			if o.Status != "pending" || o.PaidAt != nil {
				return nil
			}
			due := !o.CreatedAt.Add(24 * time.Hour).After(now)
			if !due && o.CheckoutMode == "mixed" {
				var active, attempts int64
				if err := tx.Model(&PaymentAttempt{}).Where("order_id=?", o.ID).Count(&attempts).Error; err != nil {
					return err
				}
				if err := tx.Model(&PaymentAttempt{}).Where("order_id=? AND (paid_at IS NOT NULL OR (status='pending' AND expires_at>?))", o.ID, now).Count(&active).Error; err != nil {
					return err
				}
				due = attempts > 0 && active == 0
			}
			if !due {
				return nil
			}
			if err := releaseOrderReservation(tx, &o); err != nil {
				return err
			}
			return tx.Model(&o).Updates(map[string]any{"status": "cancelled", "updated_at": now}).Error
		}); err != nil {
			return err
		}
	}
	return nil
}
