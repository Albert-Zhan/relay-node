package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	mysql "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CommerceError struct{ Message string }

func (e *CommerceError) Error() string   { return e.Message }
func commerceError(message string) error { return &CommerceError{message} }

var commerceKey = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
var couponCode = regexp.MustCompile(`^[A-Z0-9_-]{1,64}$`)

// All user commerce mutations lock users first, then account/order/product/coupon.
// Deadlock victims may retry the whole transaction, never an individual debit.
func (s *Store) commerceTx(ctx context.Context, fn func(*gorm.DB) error) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := s.DB.WithContext(ctx).Transaction(fn)
		var driver *mysql.MySQLError
		if !errors.As(err, &driver) || (driver.Number != 1213 && driver.Number != 1205) || ctx.Err() != nil {
			return err
		}
	}
	return commerceError("业务操作冲突，请稍后重试")
}
func commerceUser(tx *gorm.DB, id uint64, version int64) (User, error) {
	var user User
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		return user, err
	}
	if version > 0 {
		var account PortalAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", id).Error; err != nil {
			return user, err
		}
		if account.Disabled || account.SessionVersion != version {
			return user, ErrPortalPassword
		}
	}
	return user, nil
}
func validText(s string, max int) bool {
	return len(s) <= max && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' })
}
func ValidateProduct(p Product) error {
	if strings.TrimSpace(p.Name) == "" || !validText(p.Name, 100) || !validText(p.Description, 8000) || p.Stock < -1 || p.Stock > 1_000_000_000 || p.PerUserLimit < 0 || p.PerUserLimit > 100000 || p.Quota < 0 || p.Quota > 1<<60 || math.IsNaN(p.SpeedLimit) || math.IsInf(p.SpeedLimit, 0) || p.SpeedLimit < 0 || p.SpeedLimit > 1e9 || p.IPLimit < 0 || p.IPLimit > 100000 || p.SortOrder < -100000 || p.SortOrder > 100000 {
		return commerceError("商品名称、额度或限制不正确")
	}
	if p.Kind != "plan" && p.Kind != "time" && p.Kind != "traffic" {
		return commerceError("商品类型必须为套餐、时间包或流量包")
	}
	if p.ResetUnit != "none" && p.ResetUnit != "month" && p.ResetUnit != "day" {
		return commerceError("无效的流量重置周期")
	}
	if (p.ResetUnit == "none" && p.ResetEvery != 0) || (p.ResetUnit != "none" && (p.ResetEvery < 1 || p.ResetEvery > 3660 || (p.ResetUnit == "month" && p.ResetEvery > 120))) {
		return commerceError("重置周期须为 1–120 个月或 1–3660 天，关闭重置时填 0")
	}
	if p.Kind == "plan" && (len(p.NodeIDs) == 0 || len(p.NodeIDs) > 500 || p.TargetProductID != 0) {
		return commerceError("套餐须分配节点，不能设置目标套餐")
	}
	if p.Kind != "plan" && (len(p.NodeIDs) > 0 || p.ResetUnit != "none" || p.SpeedLimit != 0 || p.IPLimit != 0) {
		return commerceError("附加包不能修改节点、限速或周期重置")
	}
	if p.Kind == "traffic" && p.Quota <= 0 {
		return commerceError("流量包额度必须大于 0")
	}
	if p.Kind == "time" && p.Quota != 0 {
		return commerceError("时间包不能附带流量")
	}
	seen := map[uint64]bool{}
	for _, id := range p.NodeIDs {
		if id == 0 || seen[id] {
			return commerceError("节点不能重复")
		}
		seen[id] = true
	}
	if len(p.Prices) == 0 || len(p.Prices) > 20 {
		return commerceError("每个商品须设置 1–20 个价格选项")
	}
	labels := map[string]bool{}
	priceIDs := map[uint64]bool{}
	for _, price := range p.Prices {
		if price.ID > 0 && priceIDs[price.ID] {
			return commerceError("价格选项 ID 不能重复")
		}
		priceIDs[price.ID] = true
		if strings.TrimSpace(price.Label) == "" || !validText(price.Label, 64) || labels[price.Label] || price.Amount < 0 || price.Amount > MaxMoney || price.Months < 0 || price.Months > 120 || price.Days < 0 || price.Days > 3660 {
			return commerceError("周期名称、金额或有效期不正确")
		}
		labels[price.Label] = true
		if p.Kind == "traffic" {
			if price.Months != 0 || price.Days != 0 {
				return commerceError("流量包按次购买，不延长有效期")
			}
		} else if (price.Months == 0) == (price.Days == 0) {
			return commerceError("有效期必须选择月数或天数之一")
		}
	}
	return nil
}
func (s *Store) SaveProduct(ctx context.Context, p *Product, actor uint64, ip string) error {
	p.Name = strings.TrimSpace(p.Name)
	if err := ValidateProduct(*p); err != nil {
		return err
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if p.ID > 0 {
			var old Product
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, p.ID).Error; err != nil {
				return err
			}
			p.CreatedAt, p.SaleCount = old.CreatedAt, old.SaleCount
			if old.Kind != p.Kind {
				return commerceError("已创建商品不能变更类型，请另建商品")
			}
		}
		if len(p.NodeIDs) > 0 {
			var n int64
			if err := tx.Model(&Node{}).Where("id IN ? AND deleted_at IS NULL", p.NodeIDs).Count(&n).Error; err != nil {
				return err
			}
			if n != int64(len(p.NodeIDs)) {
				return commerceError("包含不存在的节点")
			}
		}
		if p.TargetProductID > 0 {
			var target Product
			if err := tx.First(&target, "id = ? AND kind = ?", p.TargetProductID, "plan").Error; err != nil {
				return commerceError("目标套餐不存在")
			}
		}
		raw, err := json.Marshal(p.NodeIDs)
		if err != nil {
			return err
		}
		if p.NodeIDs == nil {
			raw = []byte("[]")
		}
		p.NodeIDsJSON = string(raw)
		if err = tx.Omit("Prices", "NodeIDs").Save(p).Error; err != nil {
			return err
		}
		// Existing prices remain addressable by immutable order snapshots.
		if err = tx.Model(&ProductPrice{}).Where("product_id = ?", p.ID).Update("enabled", false).Error; err != nil {
			return err
		}
		for i := range p.Prices {
			price := &p.Prices[i]
			if price.ID > 0 {
				var old ProductPrice
				if err = tx.First(&old, "id = ? AND product_id = ?", price.ID, p.ID).Error; err != nil {
					return commerceError("价格选项不属于此商品")
				}
			}
			price.ProductID, price.Enabled = p.ID, true
			if err = tx.Save(price).Error; err != nil {
				return err
			}
		}
		return AuditTx(tx, actor, "commerce.product_save", fmt.Sprint(p.ID), ip)
	})
}
func (s *Store) Products(ctx context.Context, public bool) ([]Product, error) {
	rows := []Product{}
	db := s.DB.WithContext(ctx).Order("sort_order ASC,id ASC")
	if public {
		db = db.Where("enabled = ?", true)
	}
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		p := &rows[i]
		if err := json.Unmarshal([]byte(p.NodeIDsJSON), &p.NodeIDs); err != nil {
			return nil, err
		}
		p.Prices = []ProductPrice{}
		if err := s.DB.WithContext(ctx).Where("product_id = ? AND enabled = ?", p.ID, true).Order("id ASC").Find(&p.Prices).Error; err != nil {
			return nil, err
		}
		if public {
			p.NodeIDs = nil
		}
	}
	return rows, nil
}
func ValidateCoupon(c Coupon) error {
	if !couponCode.MatchString(c.Code) || !((c.Kind == "percent" && c.Value > 0 && c.Value <= 100) || (c.Kind == "fixed" && c.Value > 0 && c.Value <= MaxMoney)) || c.MinAmount < 0 || c.MinAmount > MaxMoney || c.MaxUses < 0 || c.PerUserLimit < 0 || c.PerUserLimit > 100000 {
		return commerceError("优惠码、折扣金额或使用限制不正确")
	}
	return nil
}
func (s *Store) SaveCoupon(ctx context.Context, c *Coupon, actor uint64, ip string) error {
	c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
	if err := ValidateCoupon(*c); err != nil {
		return err
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if c.ID > 0 {
			var old Coupon
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, c.ID).Error; err != nil {
				return err
			}
			c.CreatedAt, c.UsedCount = old.CreatedAt, old.UsedCount
			if old.Code != c.Code {
				return commerceError("优惠码内容不能修改，请创建新优惠码")
			}
		}
		if c.ProductID > 0 {
			var n int64
			if err := tx.Model(&Product{}).Where("id = ?", c.ProductID).Count(&n).Error; err != nil {
				return err
			}
			if n != 1 {
				return commerceError("限定商品不存在")
			}
		}
		if err := tx.Save(c).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "commerce.coupon_save", fmt.Sprint(c.ID), ip)
	})
}
func couponAllowed(tx *gorm.DB, c Coupon, user, product uint64, amount int64, now time.Time) error {
	if !c.Enabled || (c.ExpiresAt != nil && !c.ExpiresAt.After(now)) || (c.ProductID != 0 && c.ProductID != product) || amount < c.MinAmount || (c.MaxUses > 0 && c.UsedCount >= c.MaxUses) {
		return commerceError("优惠码不可用、已过期或达到使用上限")
	}
	if c.PerUserLimit > 0 {
		var used int64
		if err := tx.Model(&CommerceOrder{}).Where("user_id = ? AND coupon_id = ? AND paid_at IS NOT NULL", user, c.ID).Count(&used).Error; err != nil {
			return err
		}
		if used >= int64(c.PerUserLimit) {
			return commerceError("已达到该优惠码的个人使用上限")
		}
	}
	return nil
}
func walletChange(tx *gorm.DB, id uint64, amount int64, reference, note string, actor uint64) error {
	var wallet Wallet
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Wallet{UserID: id}).Error; err != nil {
		return err
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&wallet, "user_id = ?", id).Error; err != nil {
		return err
	}
	if amount < -wallet.Balance {
		return commerceError("账户余额不足")
	}
	if amount > MaxMoney-wallet.Balance {
		return commerceError("账户余额超出允许范围")
	}
	wallet.Balance += amount
	if err := tx.Save(&wallet).Error; err != nil {
		return err
	}
	if err := tx.Create(&WalletEntry{UserID: id, Amount: amount, BalanceAfter: wallet.Balance, Reference: reference, Note: note, AdminID: actor}).Error; err != nil {
		return err
	}
	if amount > 0 {
		return NotificationTx(tx, id, "payment", "账户余额已到账", fmt.Sprintf("到账 CNY %.2f，当前余额 CNY %.2f。请在余额记录中查看明细。", float64(amount)/100, float64(wallet.Balance)/100), "wallet:"+reference)
	}
	return nil
}
func (s *Store) AdjustWallet(ctx context.Context, id uint64, amount int64, note, key string, actor uint64, ip string) error {
	note = strings.TrimSpace(note)
	if amount == 0 || amount > MaxMoney || amount < -MaxMoney || note == "" || !validText(note, 500) || !commerceKey.MatchString(key) {
		return commerceError("请输入有效金额、入账说明和请求编号")
	}
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		if _, err := commerceUser(tx, id, 0); err != nil {
			return err
		}
		reference := fmt.Sprintf("adjust:%d:%s", id, key)
		var previous WalletEntry
		err := tx.First(&previous, "reference = ?", reference).Error
		if err == nil {
			if previous.Amount != amount || previous.Note != note || previous.AdminID != actor {
				return commerceError("请求编号已用于另一笔入账")
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err = walletChange(tx, id, amount, reference, note, actor); err != nil {
			return err
		}
		return AuditTx(tx, actor, "commerce.wallet_adjust", fmt.Sprint(id), ip)
	})
}

type OrderInput struct {
	Kind      string `json:"kind"`
	PriceID   uint64 `json:"price_id"`
	Amount    int64  `json:"amount"`
	Coupon    string `json:"coupon"`
	RequestID string `json:"request_id"`
}

func (s *Store) CreateOrder(ctx context.Context, id uint64, version int64, input OrderInput, ip string, now time.Time) (CommerceOrder, error) {
	var result CommerceOrder
	input.Coupon = strings.ToUpper(strings.TrimSpace(input.Coupon))
	if !commerceKey.MatchString(input.RequestID) || (input.Kind != "product" && input.Kind != "topup") || len(input.Coupon) > 64 {
		return result, commerceError("订单请求不正确")
	}
	raw, _ := json.Marshal(input)
	hash := secret.Hash(string(raw))
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		user, err := commerceUser(tx, id, version)
		if err != nil {
			return err
		}
		var previous CommerceOrder
		err = tx.First(&previous, "user_id = ? AND request_id = ?", id, input.RequestID).Error
		if err == nil {
			if previous.RequestHash != hash {
				return commerceError("请求编号已用于另一笔订单")
			}
			result = previous
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var pendingCount int64
		if err = tx.Model(&CommerceOrder{}).Where("user_id = ? AND status = ?", id, "pending").Count(&pendingCount).Error; err != nil {
			return err
		}
		if pendingCount >= 20 {
			return commerceError("待支付订单过多，请先支付或取消已有订单")
		}
		order := CommerceOrder{Number: secret.Token()[:32], UserID: id, RequestID: input.RequestID, RequestHash: hash, Status: "pending", CreatedAt: now.UTC(), UpdatedAt: now.UTC()}
		if input.Kind == "topup" {
			if input.Amount <= 0 || input.Amount > MaxMoney || input.Coupon != "" || input.PriceID != 0 {
				return commerceError("充值金额不正确")
			}
			order.Kind, order.ProductName, order.OriginalAmount, order.Amount, order.Snapshot = "topup", "余额充值", input.Amount, input.Amount, "{}"
		} else {
			if input.Amount != 0 || input.PriceID == 0 {
				return commerceError("商品金额由服务器计算")
			}
			var price ProductPrice
			if err = tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&price, "id = ? AND enabled = ?", input.PriceID, true).Error; err != nil {
				return commerceError("价格选项不存在或已下架")
			}
			var product Product
			if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&product, price.ProductID).Error; err != nil {
				return err
			}
			// Re-read the price under the product lock, concurrent edits may disable it.
			if err = tx.First(&price, "id = ? AND enabled = ?", input.PriceID, true).Error; err != nil {
				return commerceError("价格选项已变更，请刷新商品")
			}
			if err = productAllowed(tx, product, user, now); err != nil {
				return err
			}
			if err = json.Unmarshal([]byte(product.NodeIDsJSON), &product.NodeIDs); err != nil {
				return err
			}
			product.Prices = nil
			snapshot, err := json.Marshal(OrderSnapshot{Product: product, Price: price})
			if err != nil {
				return err
			}
			order.ProductID, order.ProductName, order.Kind, order.Snapshot, order.OriginalAmount, order.Amount = product.ID, product.Name, product.Kind, string(snapshot), price.Amount, price.Amount
			if input.Coupon != "" {
				var coupon Coupon
				if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&coupon, "code = ?", input.Coupon).Error; err != nil {
					return commerceError("优惠码不存在")
				}
				if err = couponAllowed(tx, coupon, id, product.ID, price.Amount, now); err != nil {
					return err
				}
				discount := coupon.Value
				if coupon.Kind == "percent" {
					discount = price.Amount * coupon.Value / 100
				}
				if discount > price.Amount {
					discount = price.Amount
				}
				order.CouponID, order.CouponCode, order.Discount, order.Amount = coupon.ID, coupon.Code, discount, price.Amount-discount
			}
		}
		if err = tx.Create(&order).Error; err != nil {
			return err
		}
		if err = PortalAuditTx(tx, id, "order.create", ip); err != nil {
			return err
		}
		result = order
		return nil
	})
	return result, err
}
func productAllowed(tx *gorm.DB, p Product, u User, now time.Time) error {
	if !p.Enabled || p.Stock == 0 {
		return commerceError("商品已下架或售罄")
	}
	var service UserService
	err := tx.First(&service, "user_id = ?", u.ID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if !u.Enabled && service.UserID > 0 {
		return commerceError("服务已被管理员停用，请联系管理员")
	}
	if p.Kind != "plan" {
		if service.UserID == 0 || !u.Enabled || u.ExpiresAt == nil || !u.ExpiresAt.After(now) || (p.TargetProductID > 0 && p.TargetProductID != service.ProductID) {
			return commerceError("附加包需要匹配的已开通套餐")
		}
		if p.Kind == "traffic" && (u.ExpiresAt == nil || !u.ExpiresAt.After(now) || u.Quota == 0) {
			return commerceError("流量包仅适用于有效期内的限量套餐")
		}
	}
	if p.PerUserLimit > 0 || p.NewUserOnly {
		var count int64
		q := tx.Model(&CommerceOrder{}).Where("user_id = ? AND paid_at IS NOT NULL AND kind != ?", u.ID, "topup")
		if !p.NewUserOnly {
			q = q.Where("product_id = ?", p.ID)
		}
		if err = q.Count(&count).Error; err != nil {
			return err
		}
		if (p.NewUserOnly && count > 0) || (p.PerUserLimit > 0 && count >= int64(p.PerUserLimit)) {
			return commerceError("已达到商品购买次数限制")
		}
	}
	return nil
}
func (s *Store) PayOrder(ctx context.Context, userID, orderID uint64, version int64, actor uint64, note, ip string, now time.Time) (CommerceOrder, error) {
	var result CommerceOrder
	if actor > 0 && (strings.TrimSpace(note) == "" || !validText(note, 500)) {
		return result, commerceError("确认收款必须填写收款凭据或说明")
	}
	err := s.commerceTx(ctx, func(tx *gorm.DB) error {
		var err error
		result, err = payOrderTx(tx, userID, orderID, version, actor, note, ip, "", now)
		return err
	})
	return result, err
}
func payOrderTx(tx *gorm.DB, userID, orderID uint64, version int64, actor uint64, note, ip, external string, now time.Time) (CommerceOrder, error) {
	var result CommerceOrder
	err := func() error {
		user, err := commerceUser(tx, userID, version)
		if err != nil {
			return err
		}
		var order CommerceOrder
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ? AND user_id = ?", orderID, userID).Error; err != nil {
			return err
		}
		if order.PaidAt != nil {
			result = order
			return nil
		}
		if order.Status != "pending" || !order.CreatedAt.Add(24*time.Hour).After(now) {
			return commerceError("订单已取消或超时，请重新下单")
		}
		var snapshot OrderSnapshot
		if order.Kind != "topup" {
			if err = json.Unmarshal([]byte(order.Snapshot), &snapshot); err != nil {
				return err
			}
			var current Product
			if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, order.ProductID).Error; err != nil {
				return err
			}
			if err = productAllowed(tx, current, user, now); err != nil {
				return err
			}
			// Order entitlements and prices are immutable; current sale controls still apply.
			if order.CouponID > 0 {
				var coupon Coupon
				if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&coupon, order.CouponID).Error; err != nil {
					return err
				}
				if err = couponAllowed(tx, coupon, userID, order.ProductID, order.OriginalAmount, now); err != nil {
					return err
				}
				if err = tx.Model(&coupon).Update("used_count", gorm.Expr("used_count + 1")).Error; err != nil {
					return err
				}
			}
			updates := map[string]any{"sale_count": gorm.Expr("sale_count + 1")}
			if current.Stock > 0 {
				updates["stock"] = gorm.Expr("stock - 1")
			}
			if err = tx.Model(&current).Updates(updates).Error; err != nil {
				return err
			}
		}
		if external == "" {
			var received int64
			if err := tx.Model(&PaymentAttempt{}).Where("order_id=? AND paid_at IS NOT NULL", order.ID).Count(&received).Error; err != nil {
				return err
			}
			if received > 0 {
				return commerceError("此订单已有网关收款，请在支付记录核对或重试交付，不能再次收款")
			}
		}
		if order.CheckoutMode == "mixed" && external == "" {
			return commerceError("组合支付余额已预付，请完成原网关付款；变更方式需先取消订单")
		}
		method := "wallet"
		if external != "" {
			method = external
		}
		if actor > 0 {
			method = "manual"
		} else if order.Amount == 0 {
			method = "free"
		}
		if order.Kind == "topup" {
			if actor == 0 && external == "" {
				return commerceError("充值订单需管理员核实收款")
			}
			if err = walletChange(tx, userID, order.Amount, fmt.Sprintf("topup:%d", order.ID), "充值订单 "+order.Number, actor); err != nil {
				return err
			}
		} else if actor == 0 && external == "" && order.Amount > 0 {
			if err = walletChange(tx, userID, -order.Amount, fmt.Sprintf("order:%d", order.ID), "购买 "+order.ProductName, 0); err != nil {
				return err
			}
		}
		if order.Kind != "topup" {
			if external != "" {
				order.WalletPaid = order.WalletReserved
				if order.WalletPaid > 0 {
					method = external + "+wallet"
				}
				order.WalletReserved = 0
			} else if actor == 0 {
				order.WalletPaid = order.Amount
			}
		}
		order.PaidAt, order.PaymentMethod, order.PaymentNote, order.Status, order.UpdatedAt = &now, method, strings.TrimSpace(note), "paid", now
		if order.Kind == "plan" {
			var queuedCount int64
			if err = tx.Model(&CommerceOrder{}).Where("user_id = ? AND status = ?", userID, "queued").Count(&queuedCount).Error; err != nil {
				return err
			}
			if queuedCount >= 24 {
				return commerceError("待生效套餐已达 24 个，请先使用或申请退款")
			}
			var service UserService
			found := tx.First(&service, "user_id = ?", userID).Error
			if found != nil && !errors.Is(found, gorm.ErrRecordNotFound) {
				return found
			}
			if service.UserID > 0 && user.ExpiresAt != nil && user.ExpiresAt.After(now) {
				order.Status = "queued"
			} else {
				// Previously enabled manual entitlements also need an explicit switch.
				if service.UserID == 0 && user.Enabled && (user.ExpiresAt == nil || user.ExpiresAt.After(now)) {
					order.Status = "queued"
				} else if err = activatePlan(tx, &user, &order, snapshot, now); err != nil {
					return err
				}
			}
		} else if order.Kind == "time" {
			start := now
			if user.ExpiresAt != nil && user.ExpiresAt.After(start) {
				start = *user.ExpiresAt
			}
			end := AddTerm(start, snapshot.Price.Months, snapshot.Price.Days)
			if err = tx.Model(&User{}).Where("id = ?", userID).Update("expires_at", end).Error; err != nil {
				return err
			}
			// The active plan and its reset schedule remain the same.
			var service UserService
			if err = tx.First(&service, "user_id = ?", userID).Error; err != nil {
				return err
			}
			if err = tx.Model(&CommerceOrder{}).Where("id = ?", service.OrderID).Updates(map[string]any{"status": "active", "expires_at": end, "updated_at": now}).Error; err != nil {
				return err
			}
			order.ActivatedAt = &now
		} else if order.Kind == "traffic" {
			if user.Quota > 1<<60-snapshot.Product.Quota {
				return commerceError("流量额度过大")
			}
			if err = tx.Model(&User{}).Where("id = ?", userID).Update("quota", gorm.Expr("quota + ?", snapshot.Product.Quota)).Error; err != nil {
				return err
			}
			order.ActivatedAt = &now
		} else {
			order.ActivatedAt = &now
		}
		if order.Kind != "topup" {
			if err = NotificationTx(tx, userID, "payment", "订单支付成功", fmt.Sprintf("订单 %s（%s）已支付 CNY %.2f，状态：%s。", order.Number, order.ProductName, float64(order.Amount)/100, order.Status), fmt.Sprintf("paid:%d", order.ID)); err != nil {
				return err
			}
		}
		if order.Kind == "time" || order.Kind == "traffic" {
			if err = NotificationTx(tx, userID, "plan", "附加包已生效", order.ProductName+"已生效，请在用户中心查看最新服务额度。", fmt.Sprintf("active:%d", order.ID)); err != nil {
				return err
			}
		}
		if err = tx.Save(&order).Error; err != nil {
			return err
		}
		if actor > 0 {
			err = AuditTx(tx, actor, "commerce.order_paid", fmt.Sprint(order.ID), ip)
		} else {
			err = PortalAuditTx(tx, userID, "order.pay", ip)
		}
		result = order
		return err
	}()
	return result, err
}

func activatePlan(tx *gorm.DB, user *User, order *CommerceOrder, snapshot OrderSnapshot, start time.Time) error {
	p := snapshot.Product
	var previous UserService
	previousErr := tx.First(&previous, "user_id = ?", user.ID).Error
	if previousErr != nil && !errors.Is(previousErr, gorm.ErrRecordNotFound) {
		return previousErr
	}
	if previousErr == nil && previous.OrderID != order.ID {
		var oldOrder CommerceOrder
		if err := tx.First(&oldOrder, previous.OrderID).Error; err != nil {
			return err
		}
		if oldOrder.Status == "active" {
			boundary := start
			if user.ExpiresAt != nil && user.ExpiresAt.Before(boundary) {
				boundary = *user.ExpiresAt
			}
			if err := archiveCycle(tx, *user, previous, previous.ResetIndex+1, boundary, start); err != nil {
				return err
			}
		}
	}
	end := AddTerm(start, snapshot.Price.Months, snapshot.Price.Days)
	if err := tx.Model(&CommerceOrder{}).Where("user_id = ? AND status = ? AND id != ?", user.ID, "active", order.ID).Updates(map[string]any{"status": "expired", "updated_at": start}).Error; err != nil {
		return err
	}
	if err := tx.Model(&User{}).Where("id = ?", user.ID).Updates(map[string]any{"notification_traffic_epoch": gorm.Expr("notification_traffic_epoch + 1"), "enabled": true, "quota": p.Quota, "upload": 0, "download": 0, "speed_limit": p.SpeedLimit, "ip_limit": p.IPLimit, "expires_at": end, "updated_at": start}).Error; err != nil {
		return err
	}
	if err := tx.Model(&NodeUser{}).Where("user_id = ?", user.ID).Update("enabled", false).Error; err != nil {
		return err
	}
	for _, id := range p.NodeIDs {
		if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.Assignments(map[string]any{"enabled": true})}).Create(&NodeUser{NodeID: id, UserID: user.ID, Enabled: true}).Error; err != nil {
			return err
		}
	}
	service := UserService{UserID: user.ID, OrderID: order.ID, ProductID: p.ID, ProductName: order.ProductName, BaseQuota: p.Quota, ResetUnit: p.ResetUnit, ResetEvery: p.ResetEvery, StartedAt: start, UpdatedAt: start}
	if p.ResetUnit != "none" {
		next := cycleAt(service, 1)
		service.NextResetAt = &next
	}
	if err := tx.Save(&service).Error; err != nil {
		return err
	}
	order.Status, order.ActivatedAt, order.ExpiresAt = "active", &start, &end
	user.Enabled, user.Quota, user.Upload, user.Download, user.ExpiresAt = true, p.Quota, 0, 0, &end
	user.NotificationTrafficEpoch++
	return NotificationTx(tx, user.ID, "plan", "套餐已生效", order.ProductName+"已生效，到期时间："+end.UTC().Format("2006-01-02 15:04 UTC")+"。", fmt.Sprintf("active:%d", order.ID))
}
func (s *Store) ChangeOrder(ctx context.Context, userID, orderID uint64, version int64, actor uint64, action, ip string, now time.Time) error {
	return s.commerceTx(ctx, func(tx *gorm.DB) error {
		user, err := commerceUser(tx, userID, version)
		if err != nil {
			return err
		}
		var order CommerceOrder
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, "id = ? AND user_id = ?", orderID, userID).Error; err != nil {
			return err
		}
		switch action {
		case "cancel":
			if order.Status == "cancelled" {
				return nil
			}
			if order.Status != "pending" {
				return commerceError("只能取消未支付订单")
			}
			if err := releaseOrderReservation(tx, &order); err != nil {
				return err
			}
			order.Status = "cancelled"
		case "activate":
			if order.Status == "active" {
				return nil
			}
			if order.Status != "queued" || order.Kind != "plan" {
				return commerceError("只能切换到已支付的待生效套餐")
			}
			if !user.Enabled {
				return commerceError("服务已停用，请联系管理员")
			}
			var snapshot OrderSnapshot
			if err = json.Unmarshal([]byte(order.Snapshot), &snapshot); err != nil {
				return err
			}
			if err = activatePlan(tx, &user, &order, snapshot, now); err != nil {
				return err
			}
		case "refund":
			if actor == 0 {
				return commerceError("仅管理员可以退款")
			}
			if order.Status == "refunded" {
				return nil
			}
			if order.Status != "queued" || order.PaidAt == nil {
				return commerceError("仅未生效的已支付套餐支持退款")
			}
			if err = walletChange(tx, userID, order.Amount, fmt.Sprintf("refund:%d", order.ID), "待生效套餐退款 "+order.Number, actor); err != nil {
				return err
			}
			order.Status = "refunded"
			if err = tx.Model(&Product{}).Where("id = ? AND stock >= 0", order.ProductID).Update("stock", gorm.Expr("stock + 1")).Error; err != nil {
				return err
			}
		default:
			return commerceError("不支持的订单操作")
		}
		order.UpdatedAt = now
		if err = tx.Save(&order).Error; err != nil {
			return err
		}
		if actor > 0 {
			return AuditTx(tx, actor, "commerce.order_"+action, fmt.Sprint(order.ID), ip)
		}
		return PortalAuditTx(tx, userID, "order."+action, ip)
	})
}
