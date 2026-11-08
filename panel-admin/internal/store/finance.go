package store

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"math"
	"time"
)

type FinanceDay struct {
	Day              string `json:"day"`
	ExternalReceipts int64  `json:"external_receipts"`
	ManualReceipts   int64  `json:"manual_receipts"`
	ProductPayments  int64  `json:"product_payments"`
	ProductOrders    int64  `json:"product_orders"`
	WalletPayments   int64  `json:"wallet_payments"`
	WalletRefunds    int64  `json:"wallet_refunds"`
	Topups           int64  `json:"topups"`
	GiftRedemptions  int64  `json:"gift_redemptions"`
}
type FinanceProduct struct {
	ProductID   uint64 `json:"product_id"`
	ProductName string `json:"product_name"`
	Orders      int64  `json:"orders"`
	Amount      int64  `json:"amount"`
}
type FinanceProvider struct {
	Provider string `json:"provider"`
	Count    int64  `json:"count"`
	Amount   int64  `json:"amount"`
}
type CashOverview struct {
	Gateway int64 `json:"gateway"`
	Manual  int64 `json:"manual"`
}
type FinanceReport struct {
	Today                CashOverview      `json:"today"`
	Month                CashOverview      `json:"month"`
	Lifetime             CashOverview      `json:"lifetime"`
	From                 string            `json:"from"`
	To                   string            `json:"to"`
	Currency             string            `json:"currency"`
	Totals               FinanceDay        `json:"totals"`
	Days                 []FinanceDay      `json:"days"`
	Products             []FinanceProduct  `json:"products"`
	Providers            []FinanceProvider `json:"providers"`
	ReviewReceipts       int64             `json:"review_receipts"`
	CurrentWalletBalance int64             `json:"current_wallet_balance"`
	CurrentReserved      int64             `json:"current_reserved"`
}

func FinanceRange(from, to string) (time.Time, time.Time, error) {
	a, e := time.Parse("2006-01-02", from)
	if e != nil {
		return a, a, commerceError("请输入 UTC 起始日期")
	}
	b, e := time.Parse("2006-01-02", to)
	if e != nil || b.Before(a) || b.Sub(a) > 365*24*time.Hour {
		return a, b, commerceError("日期范围须为 1–366 天")
	}
	return a, b.AddDate(0, 0, 1), nil
}
func (s *Store) Finance(ctx context.Context, from, to string) (FinanceReport, error) {
	a, b, err := FinanceRange(from, to)
	r := FinanceReport{From: from, To: to, Currency: "CNY", Days: []FinanceDay{}, Products: []FinanceProduct{}, Providers: []FinanceProvider{}}
	if err != nil {
		return r, err
	}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		days := map[string]*FinanceDay{}
		for d := a; d.Before(b); d = d.AddDate(0, 0, 1) {
			key := d.Format("2006-01-02")
			days[key] = &FinanceDay{Day: key}
		}
		var receipts []struct {
			Day    string
			Amount int64
		}
		if err := tx.Table("payment_receipts").Select("DATE_FORMAT(created_at,'%Y-%m-%d') day,COALESCE(SUM(amount),0) amount").Where("created_at>=? AND created_at<?", a, b).Group("day").Scan(&receipts).Error; err != nil {
			return err
		}
		for _, x := range receipts {
			if d := days[x.Day]; d != nil {
				d.ExternalReceipts = x.Amount
			}
		}
		var orders []FinanceDay
		if err := tx.Model(&CommerceOrder{}).Select(`DATE_FORMAT(paid_at,'%Y-%m-%d') day,COALESCE(SUM(IF(payment_method='manual',amount,0)),0) manual_receipts,COALESCE(SUM(IF(kind<>'topup',amount,0)),0) product_payments,COALESCE(SUM(IF(kind<>'topup',1,0)),0) product_orders,COALESCE(SUM(wallet_paid),0) wallet_payments,COALESCE(SUM(IF(kind='topup',amount,0)),0) topups`).Where("paid_at>=? AND paid_at<?", a, b).Group("day").Scan(&orders).Error; err != nil {
			return err
		}
		for _, x := range orders {
			if d := days[x.Day]; d != nil {
				d.ManualReceipts = x.ManualReceipts
				d.ProductPayments = x.ProductPayments
				d.ProductOrders = x.ProductOrders
				d.WalletPayments = x.WalletPayments
				d.Topups = x.Topups
			}
		}
		var refunds []struct {
			Day    string
			Amount int64
		}
		if err := tx.Model(&WalletEntry{}).Select("DATE_FORMAT(created_at,'%Y-%m-%d') day,COALESCE(SUM(amount),0) amount").Where("created_at>=? AND created_at<? AND reference LIKE 'refund:%'", a, b).Group("day").Scan(&refunds).Error; err != nil {
			return err
		}
		for _, x := range refunds {
			if d := days[x.Day]; d != nil {
				d.WalletRefunds = x.Amount
			}
		}
		var gifts []struct {
			Day    string
			Amount int64
		}
		if err := tx.Model(&GiftCard{}).Select("DATE_FORMAT(redeemed_at,'%Y-%m-%d') day,COALESCE(SUM(amount),0) amount").Where("redeemed_at>=? AND redeemed_at<? AND status='redeemed'", a, b).Group("day").Scan(&gifts).Error; err != nil {
			return err
		}
		for _, x := range gifts {
			if d := days[x.Day]; d != nil {
				d.GiftRedemptions = x.Amount
			}
		}
		for d := a; d.Before(b); d = d.AddDate(0, 0, 1) {
			v := *days[d.Format("2006-01-02")]
			r.Days = append(r.Days, v)
			for _, pair := range []struct {
				target *int64
				value  int64
			}{{&r.Totals.ExternalReceipts, v.ExternalReceipts}, {&r.Totals.ManualReceipts, v.ManualReceipts}, {&r.Totals.ProductPayments, v.ProductPayments}, {&r.Totals.ProductOrders, v.ProductOrders}, {&r.Totals.WalletPayments, v.WalletPayments}, {&r.Totals.WalletRefunds, v.WalletRefunds}, {&r.Totals.Topups, v.Topups}, {&r.Totals.GiftRedemptions, v.GiftRedemptions}} {
				if pair.value < 0 || *pair.target > math.MaxInt64-pair.value {
					return commerceError("报表汇总超出允许范围")
				}
				*pair.target += pair.value
			}
		}
		if err := tx.Model(&CommerceOrder{}).Select("product_id,product_name,COUNT(*) orders,SUM(amount) amount").Where("paid_at>=? AND paid_at<? AND kind<>'topup'", a, b).Group("product_id,product_name").Order("amount DESC,product_id").Limit(30).Scan(&r.Products).Error; err != nil {
			return err
		}
		if err := tx.Table("payment_receipts").Select("provider,COUNT(*) count,SUM(amount) amount").Where("created_at>=? AND created_at<?", a, b).Group("provider").Order("provider").Scan(&r.Providers).Error; err != nil {
			return err
		}
		if err := tx.Table("payment_receipts r").Select("COALESCE(SUM(r.amount),0)").Joins("JOIN payment_attempts a ON a.id=r.attempt_id").Where("r.created_at>=? AND r.created_at<? AND a.status='review'", a, b).Scan(&r.ReviewReceipts).Error; err != nil {
			return err
		}

		now := time.Now().UTC()
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		var cash struct {
			Lifetime int64
			Today    int64
			Month    int64
		}
		if err := tx.Table("payment_receipts").Select("COALESCE(SUM(amount),0) lifetime,COALESCE(SUM(IF(created_at>=?,amount,0)),0) today,COALESCE(SUM(IF(created_at>=?,amount,0)),0) month", today, month).Where("created_at<=?", now).Scan(&cash).Error; err != nil {
			return err
		}
		r.Lifetime.Gateway, r.Today.Gateway, r.Month.Gateway = cash.Lifetime, cash.Today, cash.Month
		cash = struct {
			Lifetime int64
			Today    int64
			Month    int64
		}{}
		if err := tx.Model(&CommerceOrder{}).Select("COALESCE(SUM(amount),0) lifetime,COALESCE(SUM(IF(paid_at>=?,amount,0)),0) today,COALESCE(SUM(IF(paid_at>=?,amount,0)),0) month", today, month).Where("paid_at<=? AND payment_method='manual'", now).Scan(&cash).Error; err != nil {
			return err
		}
		r.Lifetime.Manual, r.Today.Manual, r.Month.Manual = cash.Lifetime, cash.Today, cash.Month
		for _, v := range []CashOverview{r.Lifetime, r.Today, r.Month} {
			if v.Manual < 0 || v.Gateway < 0 || v.Manual > math.MaxInt64-v.Gateway {
				return commerceError("收款汇总超出允许范围")
			}
		}
		if err := tx.Model(&Wallet{}).Select("COALESCE(SUM(balance),0)").Scan(&r.CurrentWalletBalance).Error; err != nil {
			return err
		}
		return tx.Model(&CommerceOrder{}).Select("COALESCE(SUM(wallet_reserved),0)").Scan(&r.CurrentReserved).Error
	})
	return r, err
}
func FinanceBody(r FinanceReport) string {
	return fmt.Sprintf("统计日期：%s 至 %s（UTC）\n网关已确认收款：%s\n人工确认收款：%s\n商品支付总额：%s（%d 笔）\n其中余额支付：%s\n充值入账订单：%s\n充值码兑换入账：%s\n套餐退款至余额：%s\n待核对网关收款：%s\n\n收款与商品消费是不同口径，请勿相加；充值码兑换不表示新增现金收款；网关金额未扣手续费及网关侧退款。", r.From, r.To, CNY(r.Totals.ExternalReceipts), CNY(r.Totals.ManualReceipts), CNY(r.Totals.ProductPayments), r.Totals.ProductOrders, CNY(r.Totals.WalletPayments), CNY(r.Totals.Topups), CNY(r.Totals.GiftRedemptions), CNY(r.Totals.WalletRefunds), CNY(r.ReviewReceipts))
}
func CNY(v int64) string {
	sign := ""
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("CNY %s%d.%02d", sign, v/100, v%100)
}
