package httpapi

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

type fakeGateway struct {
	mu   sync.Mutex
	rows map[string]payments.Result
}

func (g *fakeGateway) Create(ctx context.Context, i payments.Invoice) (payments.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.rows[i.Number]
	if !ok {
		r = payments.Result{Number: i.Number, ID: "gateway-" + i.Number, Currency: "CNY", Amount: i.Amount, Status: "check", Checkout: "https://pay.cryptomus.com/pay/" + i.Number}
		g.rows[i.Number] = r
	}
	return r, nil
}
func (g *fakeGateway) Query(ctx context.Context, n string) (payments.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.rows[n], nil
}
func (g *fakeGateway) Verify(raw []byte, contentType string) (string, error) {
	if !strings.HasPrefix(string(raw), "signed:") {
		return "", payments.ErrSignature
	}
	return strings.TrimPrefix(string(raw), "signed:"), nil
}
func (g *fakeGateway) update(n string, fn func(*payments.Result)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r := g.rows[n]
	fn(&r)
	g.rows[n] = r
}
func paymentAttempt(t *testing.T, p portalClient, id uint64) store.PaymentAttempt {
	t.Helper()
	out := responseMap(t, p.request("POST", fmt.Sprintf("/api/user/orders/%d/checkout", id), map[string]any{"provider": "cryptomus"}, nil), 200)
	if len(out["items"].([]any)) != 1 {
		t.Fatal(out)
	}
	var row store.PaymentAttempt
	if err := p.f.app.Store.DB.Where("order_id = ?", id).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}
func TestPaymentSettlementReplayAndIsolation(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "payment-alice@example.com")
	bob, _ := commercePerson(t, f, "payment-bob@example.com")
	gateway := &fakeGateway{rows: map[string]payments.Result{}}
	f.app.Payments.Gateways["cryptomus"] = gateway
	topup := responseMap(t, alice.request("POST", "/api/user/orders", map[string]any{"kind": "topup", "amount": 1234, "request_id": "gateway-topup-001"}, nil), 201)
	id := uint64(topup["id"].(float64))
	attempt := paymentAttempt(t, alice, id)
	again := paymentAttempt(t, alice, id)
	if again.Number != attempt.Number {
		t.Fatal("duplicate payment invoice")
	}
	responseMap(t, bob.request("GET", fmt.Sprintf("/api/user/orders/%d/payments", id), nil, nil), 404)
	responseMap(t, bob.request("POST", fmt.Sprintf("/api/user/orders/%d/query-payment", id), map[string]any{"payment_id": attempt.ID}, nil), 404)
	gateway.update(attempt.Number, func(r *payments.Result) { r.Paid = true; r.Final = true; r.Status = "paid" })
	before := bob.request("POST", "/api/payment/cryptomus/notify", "forged", nil)
	if before.Code != 400 {
		t.Fatal(before.Code)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.app.Payments.Query(context.Background(), attempt, "callback"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	notify := httptest.NewRequest("POST", "/api/payment/cryptomus/notify", strings.NewReader("signed:"+attempt.Number))
	response := httptest.NewRecorder()
	f.app.Router.ServeHTTP(response, notify)
	if response.Code != 200 {
		t.Fatal("valid callback rejected", response.Code)
	}
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/payments/%d/query", attempt.ID), nil, nil), 200)
	responseMap(t, alice.request("GET", "/api/admin/payments", nil, nil), 401)
	var wallet store.Wallet
	if err := f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID).Error; err != nil || wallet.Balance != 1234 {
		t.Fatal(wallet, err)
	}
	var entries int64
	f.app.Store.DB.Model(&store.WalletEntry{}).Where("user_id = ?", a.UserID).Count(&entries)
	if entries != 1 {
		t.Fatal("duplicate topup", entries)
	}
	var receipts int64
	f.app.Store.DB.Model(&store.PaymentReceipt{}).Count(&receipts)
	if receipts != 1 {
		t.Fatal(receipts)
	}
	_, price := commercePlan(t, f, "Gateway plan", 1)
	order := responseMap(t, alice.request("POST", "/api/user/orders", map[string]any{"kind": "product", "price_id": price, "request_id": "gateway-plan-001"}, nil), 201)
	oid := uint64(order["id"].(float64))
	plan := paymentAttempt(t, alice, oid)
	gateway.update(plan.Number, func(r *payments.Result) { r.Status = "wrong_amount"; r.Final = true })
	if err := f.app.Payments.Query(context.Background(), plan, "callback"); err != nil {
		t.Fatal(err)
	}
	var saved store.CommerceOrder
	f.app.Store.DB.First(&saved, oid)
	if saved.PaidAt != nil {
		t.Fatal("underpayment delivered")
	}
	gateway.update(plan.Number, func(r *payments.Result) { r.Status = "paid"; r.Paid = true; r.Final = true; r.Amount++ })
	if err := f.app.Payments.Query(context.Background(), plan, "callback"); err != nil {
		t.Fatal(err)
	}
	f.app.Store.DB.First(&saved, oid)
	if saved.PaidAt != nil {
		t.Fatal("mismatched amount delivered")
	}
	gateway.update(plan.Number, func(r *payments.Result) { r.Amount--; r.Status = "paid_over" })
	for _, field := range []string{"currency", "number", "id"} {
		original, _ := gateway.Query(context.Background(), plan.Number)
		gateway.update(plan.Number, func(r *payments.Result) {
			switch field {
			case "currency":
				r.Currency = "USD"
			case "number":
				r.Number = "other-order"
			case "id":
				r.ID = "foreign-transaction"
			}
		})
		if err := f.app.Payments.Query(context.Background(), plan, "callback"); err != nil {
			t.Fatal(err)
		}
		f.app.Store.DB.First(&saved, oid)
		if saved.PaidAt != nil {
			t.Fatal("binding mismatch delivered", field)
		}
		gateway.update(plan.Number, func(r *payments.Result) { *r = original })
	}
	if err := f.app.Payments.Query(context.Background(), plan, "admin"); err != nil {
		t.Fatal(err)
	}
	f.app.Store.DB.First(&saved, oid)
	if saved.Status != "active" || saved.PaymentMethod != "cryptomus" {
		t.Fatal(saved)
	}
	f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID)
	if wallet.Balance != 1234 {
		t.Fatal("gateway purchase debited wallet")
	}
	responseMap(t, alice.request("POST", fmt.Sprintf("/api/user/orders/%d/pay", oid), nil, nil), 200)
	// A slow precreate response carries no Alipay trade ID and cannot undo a receipt.
	if err := f.app.Store.RecordPayment(context.Background(), plan.ID, payments.Result{Number: plan.Number, Currency: "CNY", Amount: 1000, Status: "WAIT_BUYER_PAY"}, "create", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	f.app.Store.DB.First(&plan, plan.ID)
	if plan.Status != "paid" || plan.Issue != "" {
		t.Fatal("late precreate downgraded receipt", plan.Status)
	}
	gateway.update(plan.Number, func(r *payments.Result) { r.Status = "refund_paid"; r.Paid = false })
	if err := f.app.Payments.Query(context.Background(), plan, "callback"); err != nil {
		t.Fatal(err)
	}
	f.app.Store.DB.First(&plan, plan.ID)
	if plan.Status != "review" {
		t.Fatal("refund hidden", plan.Status)
	}
}
func TestPaymentLateArrivalAndDuplicateSources(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "late-payment@example.com")
	gateway := &fakeGateway{rows: map[string]payments.Result{}}
	f.app.Payments.Gateways["cryptomus"] = gateway
	for i := 0; i < 2; i++ {
		o := responseMap(t, p.request("POST", "/api/user/orders", map[string]any{"kind": "topup", "amount": 500, "request_id": fmt.Sprintf("late-topup-%03d", i)}, nil), 201)
		id := uint64(o["id"].(float64))
		attempt := paymentAttempt(t, p, id)
		if i == 0 {
			responseMap(t, p.request("POST", fmt.Sprintf("/api/user/orders/%d/cancel", id), nil, nil), 200)
		} else {
			responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/orders/%d/pay", id), map[string]any{"note": "manual receipt"}, nil), 200)
		}
		gateway.update(attempt.Number, func(r *payments.Result) { r.Paid = true; r.Final = true; r.Status = "paid" })
		if err := f.app.Payments.Query(context.Background(), attempt, "callback"); err != nil {
			t.Fatal(err)
		}
		f.app.Store.DB.First(&attempt, attempt.ID)
		if attempt.Status != "review" || attempt.PaidAt == nil {
			t.Fatal(attempt)
		}
	}
	var wallet store.Wallet
	f.app.Store.DB.First(&wallet, "user_id = ?", a.UserID)
	if wallet.Balance != 500 {
		t.Fatal("late or duplicate payment double credited", wallet)
	}
	var row store.PaymentAttempt
	f.app.Store.DB.First(&row)
	now := time.Now().Add(time.Hour)
	claimed, err := f.app.Store.ClaimPaymentQuery(context.Background(), row.ID, now, false)
	if !claimed || err != nil {
		t.Fatal(claimed, err)
	}
	claimed, err = f.app.Store.ClaimPaymentQuery(context.Background(), row.ID, now, false)
	if claimed || err != nil {
		t.Fatal("duplicate worker claim")
	}
}

func TestPaymentKeepsReceiptWhenFulfillmentUnavailable(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "stock-payment@example.com")
	gateway := &fakeGateway{rows: map[string]payments.Result{}}
	f.app.Payments.Gateways["cryptomus"] = gateway
	product, price := commercePlan(t, f, "Sold out after invoice", 1)
	raw := responseMap(t, p.request("POST", "/api/user/orders", map[string]any{"kind": "product", "price_id": price, "request_id": "stock-invoice-001"}, nil), 201)
	id := uint64(raw["id"].(float64))
	attempt := paymentAttempt(t, p, id)
	if err := f.app.Store.DB.Model(&store.Product{}).Where("id = ?", product).Update("stock", 0).Error; err != nil {
		t.Fatal(err)
	}
	gateway.update(attempt.Number, func(r *payments.Result) { r.Paid = true; r.Final = true; r.Status = "paid" })
	if err := f.app.Payments.Query(context.Background(), attempt, "callback"); err != nil {
		t.Fatal(err)
	}
	f.app.Store.DB.First(&attempt, attempt.ID)
	if attempt.Status != "review" || attempt.PaidAt == nil {
		t.Fatal(attempt)
	}
	var order store.CommerceOrder
	f.app.Store.DB.First(&order, id)
	if order.PaidAt != nil || order.Status != "pending" {
		t.Fatal("invalid sale fulfilled")
	}
	var receipt store.PaymentReceipt
	if err := f.app.Store.DB.First(&receipt, "attempt_id = ?", attempt.ID).Error; err != nil {
		t.Fatal("receipt lost", err)
	}
	var user store.User
	f.app.Store.DB.First(&user, a.UserID)
	if user.Enabled {
		t.Fatal("service enabled for sold-out order")
	}
}
