package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

func commercePlan(t *testing.T, f *subscriptionFixture, name string, stock int64) (uint64, uint64) {
	t.Helper()
	node := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": name + " node", "address": "node.example.com", "protocol": "ss2022", "enabled": true, "traffic_rate": 1, "settings": map[string]any{"port": 443, "method": "2022-blake3-aes-128-gcm"}}, nil), 200)
	product := responseMap(t, f.request("POST", "/api/admin/products", map[string]any{"name": name, "description": "Calendar plan", "kind": "plan", "enabled": true, "stock": stock, "quota": 1000, "node_ids": []uint64{uint64(node["id"].(float64))}, "reset_unit": "month", "reset_every": 1, "prices": []map[string]any{{"label": "年付", "amount": 1000, "months": 12}}}, nil), 200)
	return uint64(product["id"].(float64)), uint64(product["prices"].([]any)[0].(map[string]any)["id"].(float64))
}
func commercePerson(t *testing.T, f *subscriptionFixture, email string) (portalClient, store.PortalAccount) {
	t.Helper()
	responseMap(t, (portalClient{f: f}).request("POST", "/api/user/register", portalRegisterBody(email), nil), 201)
	var account store.PortalAccount
	if err := f.app.Store.DB.First(&account, "email = ?", email).Error; err != nil {
		t.Fatal(err)
	}
	return portalSignIn(t, f, email, portalTestPassword), account
}
func commerceCredit(t *testing.T, f *subscriptionFixture, id uint64, amount int64, key string) {
	t.Helper()
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/users/%d/wallet", id), map[string]any{"amount": amount, "note": "verified test credit", "request_id": key}, nil), 200)
}
func TestCommerceCheckoutIsolationAndLedger(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "alice@example.com")
	bob, b := commercePerson(t, f, "bob@example.com")
	_, price := commercePlan(t, f, "Annual", -1)
	commerceCredit(t, f, a.UserID, 5000, "credit-0001")
	commerceCredit(t, f, a.UserID, 5000, "credit-0001")
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/users/%d/wallet", a.UserID), map[string]any{"amount": 1, "note": "changed request", "request_id": "credit-0001"}, nil), 409)
	responseMap(t, alice.request("POST", "/api/user/orders", map[string]any{"kind": "product", "price_id": price, "request_id": "forged-0001", "amount": 1}, nil), 409)
	input := map[string]any{"kind": "product", "price_id": price, "request_id": "purchase-0001"}
	order := responseMap(t, alice.request("POST", "/api/user/orders", input, nil), 201)
	duplicate := responseMap(t, alice.request("POST", "/api/user/orders", input, nil), 201)
	if duplicate["id"] != order["id"] {
		t.Fatal("duplicate order")
	}
	id := uint64(order["id"].(float64))
	path := fmt.Sprintf("/api/user/orders/%d/pay", id)
	responseMap(t, bob.request("POST", path, nil, nil), 404)
	responseMap(t, alice.request("POST", path, nil, map[string]string{"X-CSRF-Token": ""}), 403)
	paid := responseMap(t, alice.request("POST", path, nil, nil), 200)
	if paid["status"] != "active" {
		t.Fatal(paid)
	}
	responseMap(t, alice.request("POST", path, nil, nil), 200)
	var wallet store.Wallet
	f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID)
	if wallet.Balance != 4000 {
		t.Fatal("duplicate debit/credit", wallet.Balance)
	}
	var count int64
	f.app.Store.DB.Model(&store.WalletEntry{}).Where("user_id = ?", a.UserID).Count(&count)
	if count != 2 {
		t.Fatal("ledger entries", count)
	}
	var user store.User
	f.app.Store.DB.First(&user, a.UserID)
	if !user.Enabled || user.Quota != 1000 || user.ExpiresAt == nil {
		t.Fatal("entitlements not activated")
	}
	own := responseMap(t, bob.request("GET", fmt.Sprintf("/api/user/orders?user_id=%d", a.UserID), nil, nil), 200)
	if own["total"] != float64(0) {
		t.Fatal("order isolation")
	}
	profile := responseMap(t, bob.request("GET", fmt.Sprintf("/api/user/billing?user_id=%d", a.UserID), nil, nil), 200)
	if profile["wallet"].(map[string]any)["user_id"] != float64(b.UserID) {
		t.Fatal("wallet isolation")
	}
	responseMap(t, alice.request("POST", fmt.Sprintf("/api/admin/users/%d/wallet", a.UserID), map[string]any{"amount": 9999}, nil), 401)
	topup := responseMap(t, alice.request("POST", "/api/user/orders", map[string]any{"kind": "topup", "amount": 500, "request_id": "topup-order-001"}, nil), 201)
	tid := uint64(topup["id"].(float64))
	responseMap(t, alice.request("POST", fmt.Sprintf("/api/user/orders/%d/pay", tid), nil, nil), 409)
	for i := 0; i < 2; i++ {
		responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/orders/%d/pay", tid), map[string]any{"note": "bank receipt test-001"}, nil), 200)
	}
	f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID)
	if wallet.Balance != 4500 {
		t.Fatal("topup duplicated", wallet.Balance)
	}
	public := responseMap(t, (portalClient{f: f}).request("GET", "/api/public/products", nil, nil), 200)
	raw, _ := json.Marshal(public)
	if strings.Contains(string(raw), "node_ids") || strings.Contains(string(raw), "node.example.com") {
		t.Fatal("public catalog exposes nodes")
	}
}
func TestCommerceConcurrentStockCouponAndSnapshots(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "stock-a@example.com")
	_, b := commercePerson(t, f, "stock-b@example.com")
	product, price := commercePlan(t, f, "Last copy", 1)
	for _, id := range []uint64{a.UserID, b.UserID} {
		commerceCredit(t, f, id, 5000, fmt.Sprintf("credit-stock-%d", id))
	}
	now := time.Now().UTC()
	orders := []store.CommerceOrder{}
	for i, account := range []store.PortalAccount{a, b} {
		o, err := f.app.Store.CreateOrder(context.Background(), account.UserID, account.SessionVersion, store.OrderInput{Kind: "product", PriceID: price, RequestID: fmt.Sprintf("stock-order-%d", i)}, "test", now)
		if err != nil {
			t.Fatal(err)
		}
		orders = append(orders, o)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i, account := range []store.PortalAccount{a, b} {
		wg.Add(1)
		go func(i int, account store.PortalAccount) {
			defer wg.Done()
			_, err := f.app.Store.PayOrder(context.Background(), account.UserID, orders[i].ID, account.SessionVersion, 0, "", "test", now)
			results <- err
		}(i, account)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			if _, ok := err.(*store.CommerceError); !ok {
				t.Fatal(err)
			}
		}
	}
	if successes != 1 {
		t.Fatal("oversold", successes)
	}
	var p store.Product
	f.app.Store.DB.First(&p, product)
	if p.Stock != 0 || p.SaleCount != 1 {
		t.Fatal("stock counters", p)
	}
	var total int64
	f.app.Store.DB.Model(&store.Wallet{}).Select("SUM(balance)").Scan(&total)
	if total != 9000 {
		t.Fatal("failed checkout charged", total)
	}
	// A pending order honors its original price and rights after product editing.
	f.app.Store.DB.Model(&store.Product{}).Where("id = ?", product).Updates(map[string]any{"stock": -1, "quota": 9000})
	f.app.Store.DB.Model(&store.ProductPrice{}).Where("id = ?", price).Update("amount", 2000)
	var pending store.CommerceOrder
	f.app.Store.DB.First(&pending, "status = ?", "pending")
	account := a
	if pending.UserID == b.UserID {
		account = b
	}
	if _, err := f.app.Store.PayOrder(context.Background(), account.UserID, pending.ID, account.SessionVersion, 0, "", "test", now); err != nil {
		t.Fatal(err)
	}
	var user store.User
	f.app.Store.DB.First(&user, account.UserID)
	if user.Quota != 1000 {
		t.Fatal("snapshot changed", user.Quota)
	}
	responseMap(t, f.request("POST", "/api/admin/coupons", map[string]any{"code": "ONLYONE", "kind": "percent", "value": 50, "enabled": true, "max_uses": 1, "per_user_limit": 1}, nil), 200)
	orders = nil
	for i, account := range []store.PortalAccount{a, b} {
		o, err := f.app.Store.CreateOrder(context.Background(), account.UserID, account.SessionVersion, store.OrderInput{Kind: "product", PriceID: price, Coupon: "ONLYONE", RequestID: fmt.Sprintf("coupon-order-%d", i)}, "test", now)
		if err != nil {
			t.Fatal(err)
		}
		orders = append(orders, o)
	}
	results = make(chan error, 2)
	for i, account := range []store.PortalAccount{a, b} {
		wg.Add(1)
		go func(i int, account store.PortalAccount) {
			defer wg.Done()
			_, err := f.app.Store.PayOrder(context.Background(), account.UserID, orders[i].ID, account.SessionVersion, 0, "", "test", now)
			results <- err
		}(i, account)
	}
	wg.Wait()
	close(results)
	successes = 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatal("coupon overuse", successes)
	}
}
func TestCommerceQueuedPlansResetAndRefund(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, account := commercePerson(t, f, "cycle@example.com")
	product, price := commercePlan(t, f, "Monthly reset annual", -1)
	commerceCredit(t, f, account.UserID, 20000, "cycle-credit-001")
	ctx := context.Background()
	now := time.Date(2028, 1, 31, 12, 0, 0, 0, time.UTC)
	purchase := func(key string) store.CommerceOrder {
		t.Helper()
		o, err := f.app.Store.CreateOrder(ctx, account.UserID, account.SessionVersion, store.OrderInput{Kind: "product", PriceID: price, RequestID: key}, "test", now)
		if err != nil {
			t.Fatal(err)
		}
		o, err = f.app.Store.PayOrder(ctx, account.UserID, o.ID, account.SessionVersion, 0, "", "test", now)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	first := purchase("annual-first-001")
	if first.Status != "active" {
		t.Fatal(first)
	}
	f.app.Store.DB.Model(&store.User{}).Where("id = ?", account.UserID).Updates(map[string]any{"upload": 500, "download": 200, "quota": 1500})
	queued := purchase("annual-next-001")
	if queued.Status != "queued" {
		t.Fatal(queued)
	}
	var u store.User
	f.app.Store.DB.First(&u, account.UserID)
	if u.Upload != 500 || u.Quota != 1500 {
		t.Fatal("renewal reset active period")
	}
	boundary := time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 2; i++ {
		if _, err := f.app.Store.RunCommerce(ctx, boundary); err != nil {
			t.Fatal(err)
		}
	}
	f.app.Store.DB.First(&u, account.UserID)
	if u.Upload != 0 || u.Download != 0 || u.Quota != 1000 {
		t.Fatal("cycle reset", u)
	}
	var service store.UserService
	f.app.Store.DB.First(&service, "user_id = ?", u.ID)
	if service.NextResetAt.Day() != 31 || service.NextResetAt.Month() != time.March {
		t.Fatal("calendar drift", service.NextResetAt)
	}
	var cycles int64
	f.app.Store.DB.Model(&store.ServiceCycle{}).Where("user_id = ?", u.ID).Count(&cycles)
	if cycles != 1 {
		t.Fatal("duplicate cycle", cycles)
	}
	// Multiple replicas and missed cycles reset once and advance to a future boundary.
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	late := time.Date(2028, 6, 10, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := f.app.Store.RunCommerce(ctx, late); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f.app.Store.DB.First(&service, "user_id = ?", u.ID)
	if service.ResetIndex != 4 || !service.NextResetAt.After(late) {
		t.Fatal("catch up", service)
	}
	// Refund queued orders exactly once, without touching the active plan.
	for i := 0; i < 2; i++ {
		if err := f.app.Store.ChangeOrder(ctx, u.ID, queued.ID, 0, 1, "refund", "admin", late); err != nil {
			t.Fatal(err)
		}
	}
	var wallet store.Wallet
	f.app.Store.DB.First(&wallet, "user_id = ?", u.ID)
	if wallet.Balance != 19000 {
		t.Fatal("refund duplicated", wallet.Balance)
	}
	now = late
	queued = purchase("annual-third-001")
	end := *first.ExpiresAt
	if _, err := f.app.Store.RunCommerce(ctx, end); err != nil {
		t.Fatal(err)
	}
	f.app.Store.DB.First(&service, "user_id = ?", u.ID)
	if service.OrderID != queued.ID || service.ProductID != product || !service.StartedAt.Equal(end) {
		t.Fatal("queue not activated", service)
	}
	var count int64
	f.app.Store.DB.Model(&store.CommerceOrder{}).Where("id = ? AND status = ?", first.ID, "expired").Count(&count)
	if count != 1 {
		t.Fatal("old order not expired")
	}
}

func TestCommerceAddonsAndRejectedPayments(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "addons@example.com")
	ctx := context.Background()
	now := time.Date(2028, 3, 31, 8, 0, 0, 0, time.UTC)
	product, price := commercePlan(t, f, "Plan plus add-ons", -1)
	commerceCredit(t, f, a.UserID, 5000, "addon-credit-0001")
	buy := func(price uint64, key string) store.CommerceOrder {
		t.Helper()
		o, err := f.app.Store.CreateOrder(ctx, a.UserID, a.SessionVersion, store.OrderInput{Kind: "product", PriceID: price, RequestID: key}, "test", now)
		if err != nil {
			t.Fatal(err)
		}
		o, err = f.app.Store.PayOrder(ctx, a.UserID, o.ID, a.SessionVersion, 0, "", "test", now)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	original := buy(price, "addon-base-order")
	f.app.Store.DB.Model(&store.User{}).Where("id = ?", a.UserID).Update("upload", 500)
	traffic := store.Product{Name: "Extra bytes", Description: "current cycle", Kind: "traffic", Enabled: true, Quota: 200, ResetUnit: "none", Stock: -1, TargetProductID: product, Prices: []store.ProductPrice{{Label: "按次", Amount: 100}}}
	if err := f.app.Store.SaveProduct(ctx, &traffic, 1, "test"); err != nil {
		t.Fatal(err)
	}
	buy(traffic.Prices[0].ID, "addon-traffic-001")
	var user store.User
	f.app.Store.DB.First(&user, a.UserID)
	if user.Quota != 1200 || user.Upload != 500 || !user.ExpiresAt.Equal(*original.ExpiresAt) {
		t.Fatal("traffic add-on changed other rights", user)
	}
	extraTime := store.Product{Name: "Extend month", Description: "time", Kind: "time", Enabled: true, ResetUnit: "none", Stock: -1, TargetProductID: product, Prices: []store.ProductPrice{{Label: "延长一月", Amount: 50, Months: 1}}}
	if err := f.app.Store.SaveProduct(ctx, &extraTime, 1, "test"); err != nil {
		t.Fatal(err)
	}
	buy(extraTime.Prices[0].ID, "addon-time-0001")
	f.app.Store.DB.First(&user, a.UserID)
	if user.Quota != 1200 || user.Upload != 500 || !user.ExpiresAt.Equal(store.AddTerm(*original.ExpiresAt, 1, 0)) {
		t.Fatal("time add-on reset quota or wrong expiry", user)
	}
	queued := buy(price, "addon-queued-0001")
	if queued.Status != "queued" {
		t.Fatal(queued)
	}
	f.app.Store.DB.Model(&store.User{}).Where("id = ?", a.UserID).Update("enabled", false)
	if err := f.app.Store.ChangeOrder(ctx, a.UserID, queued.ID, a.SessionVersion, 0, "activate", "test", now); err == nil {
		t.Fatal("disabled service bypassed")
	}
	var wallet store.Wallet
	f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID)
	before := wallet.Balance
	if _, err := f.app.Store.PayOrder(ctx, a.UserID, queued.ID, a.SessionVersion+1, 0, "", "test", now); err != store.ErrPortalPassword {
		t.Fatal("stale portal session", err)
	}
	f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID)
	if wallet.Balance != before {
		t.Fatal("stale request charged")
	}
	_, b := commercePerson(t, f, "empty-wallet@example.com")
	var body store.CommerceOrder
	responseMap(t, f.request("POST", "/api/admin/coupons", map[string]any{"code": "BADPERCENT", "kind": "percent", "value": 101, "enabled": true}, nil), 409)
	responseMap(t, f.request("POST", "/api/admin/coupons", map[string]any{"code": "PAYMENT10", "kind": "fixed", "value": 10, "enabled": true, "max_uses": 1}, nil), 200)
	body, err := f.app.Store.CreateOrder(ctx, b.UserID, b.SessionVersion, store.OrderInput{Kind: "product", PriceID: price, Coupon: "PAYMENT10", RequestID: "empty-wallet-order"}, "test", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.app.Store.PayOrder(ctx, b.UserID, body.ID, b.SessionVersion, 0, "", "test", now); err == nil {
		t.Fatal("negative wallet")
	}
	var coupon store.Coupon
	f.app.Store.DB.First(&coupon, "code = ?", "PAYMENT10")
	if coupon.UsedCount != 0 {
		t.Fatal("failed payment consumed coupon")
	}
	var row store.CommerceOrder
	f.app.Store.DB.First(&row, body.ID)
	if row.PaidAt != nil || row.Status != "pending" {
		t.Fatal("partial payment state")
	}
	if err = f.app.Store.AdjustWallet(ctx, b.UserID, -1, "negative credit", "credit-negative", 1, "test"); err == nil {
		t.Fatal("negative wallet adjustment")
	}
}
