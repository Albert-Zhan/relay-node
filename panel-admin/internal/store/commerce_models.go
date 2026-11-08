package store

import "time"

// Monetary amounts are CNY minor units (one fen), never floating point.
const MaxMoney int64 = 1_000_000_000_000

type Product struct {
	ID              uint64         `json:"id"`
	Name            string         `json:"name"`
	Description     string         `json:"description"`
	Kind            string         `json:"kind"`
	Enabled         bool           `json:"enabled"`
	SortOrder       int            `json:"sort_order"`
	Quota           int64          `json:"quota"`
	SpeedLimit      float64        `json:"speed_limit"`
	IPLimit         int            `json:"ip_limit"`
	NodeIDsJSON     string         `gorm:"column:node_ids" json:"-"`
	NodeIDs         []uint64       `gorm:"-" json:"node_ids,omitempty"`
	TargetProductID uint64         `json:"target_product_id"`
	ResetUnit       string         `json:"reset_unit"`
	ResetEvery      int            `json:"reset_every"`
	Stock           int64          `json:"stock"`
	SaleCount       int64          `json:"sale_count"`
	PerUserLimit    int            `json:"per_user_limit"`
	NewUserOnly     bool           `json:"new_user_only"`
	Prices          []ProductPrice `gorm:"-" json:"prices"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
}
type ProductPrice struct {
	ID        uint64 `json:"id"`
	ProductID uint64 `json:"product_id"`
	Label     string `json:"label"`
	Amount    int64  `json:"amount"`
	Months    int    `json:"months"`
	Days      int    `json:"days"`
	Enabled   bool   `json:"enabled"`
}
type Wallet struct {
	UserID    uint64    `gorm:"primaryKey" json:"user_id"`
	Balance   int64     `json:"balance"`
	UpdatedAt time.Time `json:"updated_at"`
}
type WalletEntry struct {
	ID           uint64    `json:"id"`
	UserID       uint64    `json:"user_id"`
	Amount       int64     `json:"amount"`
	BalanceAfter int64     `json:"balance_after"`
	Reference    string    `json:"reference"`
	Note         string    `json:"note"`
	AdminID      uint64    `json:"admin_id"`
	CreatedAt    time.Time `json:"created_at"`
}
type Coupon struct {
	ID           uint64     `json:"id"`
	Code         string     `json:"code"`
	Kind         string     `json:"kind"`
	Value        int64      `json:"value"`
	Enabled      bool       `json:"enabled"`
	ProductID    uint64     `json:"product_id"`
	MinAmount    int64      `json:"min_amount"`
	MaxUses      int64      `json:"max_uses"`
	PerUserLimit int        `json:"per_user_limit"`
	UsedCount    int64      `json:"used_count"`
	ExpiresAt    *time.Time `json:"expires_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}
type OrderSnapshot struct {
	Product Product      `json:"product"`
	Price   ProductPrice `json:"price"`
}
type CommerceOrder struct {
	CheckoutMode   string         `json:"checkout_mode"`
	WalletReserved int64          `json:"wallet_reserved"`
	WalletPaid     int64          `json:"wallet_paid"`
	ID             uint64         `json:"id"`
	Number         string         `json:"number"`
	UserID         uint64         `json:"user_id"`
	RequestID      string         `json:"request_id"`
	RequestHash    string         `json:"-"`
	ProductID      uint64         `json:"product_id"`
	ProductName    string         `json:"product_name"`
	Kind           string         `json:"kind"`
	Snapshot       string         `json:"-"`
	Detail         *OrderSnapshot `gorm:"-" json:"detail,omitempty"`
	OriginalAmount int64          `json:"original_amount"`
	Discount       int64          `json:"discount"`
	Amount         int64          `json:"amount"`
	CouponID       uint64         `json:"-"`
	CouponCode     string         `json:"coupon_code"`
	Status         string         `json:"status"`
	PaymentMethod  string         `json:"payment_method"`
	PaymentNote    string         `json:"payment_note"`
	PaidAt         *time.Time     `json:"paid_at"`
	ActivatedAt    *time.Time     `json:"activated_at"`
	ExpiresAt      *time.Time     `json:"expires_at"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}
type UserService struct {
	UserID      uint64     `gorm:"primaryKey" json:"user_id"`
	OrderID     uint64     `json:"order_id"`
	ProductID   uint64     `json:"product_id"`
	ProductName string     `json:"product_name"`
	BaseQuota   int64      `json:"base_quota"`
	ResetUnit   string     `json:"reset_unit"`
	ResetEvery  int        `json:"reset_every"`
	ResetIndex  int64      `json:"reset_index"`
	StartedAt   time.Time  `json:"started_at"`
	NextResetAt *time.Time `json:"next_reset_at"`
	LastResetAt *time.Time `json:"last_reset_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}
type ServiceCycle struct {
	ID         uint64    `json:"id"`
	UserID     uint64    `json:"user_id"`
	OrderID    uint64    `json:"order_id"`
	CycleIndex int64     `json:"cycle_index"`
	Upload     int64     `json:"upload"`
	Download   int64     `json:"download"`
	ResetAt    time.Time `json:"reset_at"`
	CreatedAt  time.Time `json:"created_at"`
}
