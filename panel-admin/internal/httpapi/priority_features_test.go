package httpapi

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/captcha"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/payments"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

func TestPriorityAdminMFAAndRecovery(t *testing.T) {
	f := subscriptionApp(t)
	other := &subscriptionFixture{app: f.app}
	d := responseMap(t, f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password"}, nil), 200)
	w := f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password"}, nil)
	other.cookie = w.Result().Cookies()[0]
	other.csrf = responseMap(t, w, 200)["csrf_token"].(string)
	_ = d
	responseMap(t, f.request("POST", "/api/admin/security/setup", map[string]any{"password": "wrong"}, nil), 400)
	setup := responseMap(t, f.request("POST", "/api/admin/security/setup", map[string]any{"password": "subscription-test-password"}, nil), 200)
	key := setup["secret"].(string)
	past, _ := otp.Code(key, time.Now().Unix()/30-1, 6)
	responseMap(t, f.request("POST", "/api/admin/security/enable", map[string]any{"password": "subscription-test-password", "code": past}, map[string]string{"X-CSRF-Token": ""}), 403)
	state := responseMap(t, f.request("POST", "/api/admin/security/enable", map[string]any{"password": "subscription-test-password", "code": past}, nil), 200)
	codes := state["recovery_codes"].([]any)
	if len(codes) != 10 {
		t.Fatal(state)
	}
	responseMap(t, other.request("GET", "/api/admin/session", nil, nil), 401)
	responseMap(t, f.request("GET", "/api/admin/session", nil, nil), 200)
	bare := f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password"}, nil)
	if responseMap(t, bare, 200)["mfa_required"] != true || len(bare.Result().Cookies()) > 0 {
		t.Fatal("password-only administrator session")
	}
	code, _ := otp.Code(key, time.Now().Unix()/30, 6)
	responseMap(t, f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password", "code": code}, nil), 200)
	responseMap(t, f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password", "code": code}, nil), 401)
	for i := range 2 {
		status := 200
		if i == 1 {
			status = 401
		}
		responseMap(t, f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password", "code": codes[0]}, nil), status)
	}
	if err := f.app.Store.ResetAdminMFA(context.Background(), "admin", "lost device verified via server access"); err != nil {
		t.Fatal(err)
	}
	responseMap(t, f.request("GET", "/api/admin/session", nil, nil), 401)
	responseMap(t, f.request("POST", "/api/admin/login", map[string]any{"name": "admin", "password": "subscription-test-password"}, nil), 200)
}
func mixedOrder(t *testing.T, f *subscriptionFixture, p portalClient, price uint64, key string) uint64 {
	t.Helper()
	d := responseMap(t, p.request("POST", "/api/user/orders", map[string]any{"kind": "product", "price_id": price, "request_id": key}, nil), 201)
	return uint64(d["id"].(float64))
}
func TestPriorityMixedPaymentConcurrentSettlement(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "mixed-paid@example.com")
	_, price := commercePlan(t, f, "Mixed plan", -1)
	commerceCredit(t, f, a.UserID, 400, "mixed-credit-001")
	ctx := context.Background()
	id := mixedOrder(t, f, p, price, "mixed-order-001")
	var attempts [2]store.PaymentAttempt
	var errs [2]error
	var wg sync.WaitGroup
	for i, provider := range []string{"alipay", "cryptomus"} {
		wg.Add(1)
		go func(i int, provider string) {
			defer wg.Done()
			attempts[i], errs[i] = f.app.Store.BeginPaymentWithWallet(ctx, a.UserID, id, a.SessionVersion, provider, true, time.Now().UTC())
		}(i, provider)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil || attempts[i].Amount != 600 || attempts[i].WalletAmount != 400 {
			t.Fatal(err, attempts[i])
		}
	}
	f.app.Payments.Gateways["cryptomus"] = &fakeGateway{rows: map[string]payments.Result{}}
	responseMap(t, p.request("POST", fmt.Sprintf("/api/user/orders/%d/checkout", id), map[string]any{"provider": "cryptomus", "use_wallet": true}, nil), 200)
	responseMap(t, p.request("POST", fmt.Sprintf("/api/user/orders/%d/pay", id), nil, nil), 409)
	out := payments.Result{Number: attempts[1].Number, ID: "gateway-" + attempts[1].Number, Amount: 600, Currency: "CNY", Paid: true, Final: true, Status: "paid"}
	errorsCh := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errorsCh <- f.app.Store.RecordPayment(ctx, attempts[1].ID, out, "test", time.Now().UTC())
		}()
	}
	wg.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	var order store.CommerceOrder
	f.app.Store.DB.First(&order, id)
	if order.WalletPaid != 400 || order.WalletReserved != 0 || order.Status != "active" || order.PaymentMethod != "cryptomus+wallet" {
		t.Fatal(order)
	}
	var wallet store.Wallet
	f.app.Store.DB.First(&wallet, "user_id=?", a.UserID)
	if wallet.Balance != 0 {
		t.Fatal(wallet)
	}
	var entries int64
	f.app.Store.DB.Model(&store.WalletEntry{}).Where("reference=?", fmt.Sprintf("reserve:%d", id)).Count(&entries)
	if entries != 1 {
		t.Fatal("double reserved", entries)
	}
	r, err := f.app.Store.Finance(ctx, time.Now().UTC().Format("2006-01-02"), time.Now().UTC().Format("2006-01-02"))
	if err != nil || r.Totals.ExternalReceipts != 600 || r.Totals.ProductPayments != 1000 || r.Totals.WalletPayments != 400 {
		t.Fatal(r, err)
	}
}
func TestPriorityMixedCancelExpiryAndLateReceipt(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "mixed-cancel@example.com")
	_, price := commercePlan(t, f, "Mixed cancel plan", -1)
	commerceCredit(t, f, a.UserID, 400, "mixed-cancel-credit")
	ctx := context.Background()
	for _, mode := range []string{"cancel", "expiry", "unfulfillable"} {
		id := mixedOrder(t, f, p, price, "mixed-"+mode+"-order")
		attempt, err := f.app.Store.BeginPaymentWithWallet(ctx, a.UserID, id, a.SessionVersion, "cryptomus", true, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		switch mode {
		case "cancel":
			for range 2 {
				responseMap(t, p.request("POST", fmt.Sprintf("/api/user/orders/%d/cancel", id), nil, nil), 200)
			}
		case "expiry":
			for range 2 {
				if err = f.app.Store.ExpirePendingOrders(ctx, time.Now().Add(31*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
		case "unfulfillable":
			f.app.Store.DB.Model(&store.Product{}).Where("id=(SELECT product_id FROM product_prices WHERE id=?)", price).Update("enabled", false)
		}
		result := payments.Result{Number: attempt.Number, ID: "late-" + mode, Amount: 600, Currency: "CNY", Paid: true, Final: true, Status: "paid"}
		for range 2 {
			if err = f.app.Store.RecordPayment(ctx, attempt.ID, result, "test", time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
		}
		var wallet store.Wallet
		f.app.Store.DB.First(&wallet, "user_id=?", a.UserID)
		if wallet.Balance != 400 {
			t.Fatal(mode, wallet)
		}
		var saved store.PaymentAttempt
		f.app.Store.DB.First(&saved, attempt.ID)
		if saved.Status != "review" {
			t.Fatal(mode, saved)
		}
	}
}
func TestPriorityNodeTrafficMonthlyCatchup(t *testing.T) {
	f := subscriptionApp(t)
	n := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": "Monthly node", "address": "monthly.example.com", "protocol": "ss2022", "enabled": true, "traffic_rate": 1, "traffic_reset_day": 31, "settings": map[string]any{"port": 443, "method": "2022-blake3-aes-128-gcm"}}, nil), 200)
	id := uint64(n["id"].(float64))
	start := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	due := time.Date(2027, 2, 28, 0, 0, 0, 0, time.UTC)
	now := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	db := f.app.Store.DB
	var legacy store.Node
	if err := db.First(&legacy, id).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&legacy).Updates(map[string]any{"traffic_reset_day": 0, "traffic_cycle_started_at": nil, "next_traffic_reset_at": nil, "upload": 25})
	if err := db.First(&legacy, id).Error; err != nil {
		t.Fatal(err)
	}
	legacy.TrafficResetDay = 31
	if err := f.app.Store.SaveNode(context.Background(), &legacy, 1, "test"); err != nil {
		t.Fatal(err)
	}
	if legacy.Upload != 25 || legacy.TrafficCycleStartedAt != nil || legacy.NextTrafficResetAt == nil {
		t.Fatal("enabling a legacy schedule reset counters or invented its start time", legacy)
	}
	db.Model(&store.Node{}).Where("id=?", id).Updates(map[string]any{"upload": 123, "download": 456, "traffic_cycle_started_at": start, "next_traffic_reset_at": due})
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- f.app.Store.RunNodeTrafficCycles(context.Background(), now) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var node store.Node
	db.First(&node, id)
	if node.Upload != 0 || node.Download != 0 || node.NextTrafficResetAt == nil || node.NextTrafficResetAt.Day() != 31 || node.NextTrafficResetAt.Month() != time.March {
		t.Fatal(node)
	}
	var history []store.NodeTrafficCycle
	db.Where("node_id=?", id).Find(&history)
	if len(history) != 1 || history[0].Upload != 123 || !history[0].BoundaryAt.Equal(due) {
		t.Fatal(history)
	}
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/nodes/%d/reset-traffic", id), nil, nil), 200)
	responseMap(t, f.request("GET", fmt.Sprintf("/api/admin/nodes/%d/traffic-cycles", id), nil, nil), 200)
}
func TestPriorityNodeAlertsDebounceAndCurrentState(t *testing.T) {
	f := subscriptionApp(t)
	db := f.app.Store.DB
	ctx := context.Background()
	now := time.Now().UTC()
	node := store.Node{Name: "Alert node", Address: "alert.example.com", Protocol: "ss2022", Enabled: true, APIKeyHash: secret.Hash("alert-key"), KeyCipher: []byte{1}, SettingsCipher: []byte{1}, AllowedIPs: "[]"}
	if err := db.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	runtime := store.NodeRuntime{NodeID: node.ID, ListenerReady: true, State: "running", LastSeenAt: now, ReportInterval: 60}
	if err := db.Create(&runtime).Error; err != nil {
		t.Fatal(err)
	}
	p, err := f.app.Store.OperationsPolicy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p.AlertsEnabled = true
	p.GraceSeconds = 0
	if err = f.app.Store.SaveOperationsPolicy(ctx, p, 1, "test"); err != nil {
		t.Fatal(err)
	}
	mail := &fakeMail{}
	f.app.Messages.Mail = mail
	f.app.Messages.Config.OperationsEmails = []string{"operator@example.com"}
	for _, at := range []time.Time{now, now.Add(181 * time.Second), now.Add(182 * time.Second)} {
		if err = f.app.Store.ScanNodeHealth(ctx, at); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	db.Model(&store.OperationEvent{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate/missing offline", count)
	}
	restored := now.Add(220 * time.Second)
	db.Model(&runtime).Update("last_seen_at", restored)
	if err = f.app.Store.ScanNodeHealth(ctx, restored); err != nil {
		t.Fatal(err)
	}
	if err = f.app.Messages.ExpandOperations(ctx, restored); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = f.app.Messages.DeliverOne(ctx, restored.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if mail.sent != 1 {
		t.Fatal("stale offline was sent or recovery missing", mail.sent)
	}
	db.Model(&node).Update("enabled", false)
	if err = f.app.Store.ScanNodeHealth(ctx, restored.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	db.Model(&store.OperationEvent{}).Count(&count)
	if count != 2 {
		t.Fatal("disabled node generated offline", count)
	}
}
func TestPriorityFinanceReportsAndExport(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "finance@example.com")
	_, price := commercePlan(t, f, "Finance plan", -1)
	commerceCredit(t, f, a.UserID, 5000, "finance-credit-001")
	ctx := context.Background()
	for i := range 2 {
		id := mixedOrder(t, f, p, price, fmt.Sprintf("finance-order-%d", i))
		responseMap(t, p.request("POST", fmt.Sprintf("/api/user/orders/%d/pay", id), nil, nil), 200)
		if i == 1 {
			responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/orders/%d/refund", id), nil, nil), 200)
		}
	}
	topup := responseMap(t, p.request("POST", "/api/user/orders", map[string]any{"kind": "topup", "amount": 500, "request_id": "finance-topup-001"}, nil), 201)
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/orders/%d/pay", uint64(topup["id"].(float64))), map[string]any{"note": "verified manual receipt"}, nil), 200)
	date := time.Now().UTC().Format("2006-01-02")
	r, err := f.app.Store.Finance(ctx, date, date)
	if err != nil || r.Totals.ProductPayments != 2000 || r.Totals.WalletPayments != 2000 || r.Totals.WalletRefunds != 1000 || r.Totals.Topups != 500 || r.Totals.ManualReceipts != 500 || r.Totals.ExternalReceipts != 0 || r.Today.Manual != 500 || r.Lifetime.Manual != 500 {
		t.Fatal(r, err)
	}
	responseMap(t, p.request("GET", "/api/admin/finance", nil, nil), 401)
	responseMap(t, f.request("GET", "/api/admin/finance?from=bad&to=bad", nil, nil), 409)
	csv := f.request("GET", "/api/admin/finance/export?from="+date+"&to="+date, nil, nil)
	if csv.Code != 200 || csv.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatal(csv.Code, csv.Body.String())
	}
	policy, _ := f.app.Store.OperationsPolicy(ctx)
	policy.DailyFinance = true
	policy.WeeklyFinance = true
	policy.MonthlyFinance = true
	policy.ReportHourUTC = 0
	if err = f.app.Store.SaveOperationsPolicy(ctx, policy, 1, "test"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = f.app.Messages.ScanOperations(ctx, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	f.app.Store.DB.Model(&store.OperationEvent{}).Where("kind LIKE 'finance_%'").Count(&count)
	if count != 3 {
		t.Fatal("report periods duplicated", count)
	}
}

type fakeChallenge struct{ Calls int }

func (v *fakeChallenge) Verify(_ context.Context, token, ip, host, action string) error {
	v.Calls++
	if token != "valid" || action != "register" || host != "panel.test" {
		return captcha.ErrChallenge
	}
	return nil
}
func TestPriorityRegistrationCaptchaDomainsAndEmailProof(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	v := &fakeChallenge{}
	f.app.Captcha = v
	ctx := context.Background()
	policy, _ := f.app.Store.RegistrationPolicy(ctx)
	policy.CaptchaEnabled = true
	policy.DomainMode = "allow"
	policy.Domains = []string{"example.com"}
	if err := f.app.Store.SaveRegistrationPolicy(ctx, policy, 1, "test"); err != nil {
		t.Fatal(err)
	}
	anon := portalClient{f: f}
	body := portalRegisterBody("blocked@evil.com")
	body["captcha_token"] = "valid"
	responseMap(t, anon.request("POST", "/api/user/register", body, nil), 400)
	if v.Calls != 0 {
		t.Fatal("filtered domain reached verification")
	}
	body = portalRegisterBody("valid@example.com")
	responseMap(t, anon.request("POST", "/api/user/register", body, nil), 400)
	body["captcha_token"] = "valid"
	responseMap(t, anon.request("POST", "/api/user/register", body, nil), 201)
	portalSignIn(t, f, "valid@example.com", portalTestPassword)
	if _, err := f.app.Store.RegisterPortal(ctx, "bypass", "bypass@example.com", portalTestPassword, "test"); !errors.Is(err, store.ErrRegistrationPolicy) {
		t.Fatal("store registration bypassed policy", err)
	}
	mail := &fakeMail{}
	f.app.Mail = mail
	code := responseMap(t, anon.request("POST", "/api/user/email-code", map[string]any{"email": "proof@example.com", "purpose": "register", "captcha_token": "valid"}, nil), 202)
	body = portalRegisterBody("proof@example.com")
	body["challenge_id"], body["code"] = code["challenge_id"], mail.code
	calls := v.Calls
	responseMap(t, anon.request("POST", "/api/user/register", body, nil), 201)
	if v.Calls != calls {
		t.Fatal("single-use challenge verified twice")
	}
	var badPolicy store.RegistrationPolicy
	f.app.Store.DB.First(&badPolicy, 1)
	badPolicy.DomainMode = "deny"
	badPolicy.Domains = []string{"example.com"}
	if err := f.app.Store.SaveRegistrationPolicy(ctx, badPolicy, 1, "test"); err != nil {
		t.Fatal(err)
	}
	portalSignIn(t, f, "valid@example.com", portalTestPassword)
}

func TestPriorityMixedReceivedPaymentRecovery(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "mixed-recovery@example.com")
	product, price := commercePlan(t, f, "Recovery plan", -1)
	commerceCredit(t, f, a.UserID, 400, "recovery-credit-001")
	ctx := context.Background()
	id := mixedOrder(t, f, p, price, "mixed-recovery-order")
	attempt, err := f.app.Store.BeginPaymentWithWallet(ctx, a.UserID, id, a.SessionVersion, "cryptomus", true, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	db := f.app.Store.DB
	db.Model(&store.Product{}).Where("id=?", product).Update("enabled", false)
	paid := payments.Result{Number: attempt.Number, ID: "recovery-payment-id", Amount: 600, Currency: "CNY", Paid: true, Final: true, Status: "paid"}
	if err = f.app.Store.RecordPayment(ctx, attempt.ID, paid, "test", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/orders/%d/pay", id), map[string]any{"note": "must not count cash twice"}, nil), 409)
	if err = f.app.Store.RetryPaymentDelivery(ctx, attempt.ID, 1, paid, "product still disabled", "test", time.Now().UTC()); err == nil {
		t.Fatal("disabled product delivered")
	}
	var wallet store.Wallet
	db.First(&wallet, "user_id=?", a.UserID)
	if wallet.Balance != 400 {
		t.Fatal("failed recovery consumed held funds")
	}
	db.Model(&store.Product{}).Where("id=?", product).Update("enabled", true)
	f.app.Payments.Gateways["cryptomus"] = &fakeGateway{rows: map[string]payments.Result{attempt.Number: paid}}
	for range 2 {
		responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/payments/%d/fulfill", attempt.ID), map[string]any{"confirm": true, "note": "verified original receipt and restored product"}, nil), 200)
	}
	db.First(&wallet, "user_id=?", a.UserID)
	if wallet.Balance != 0 {
		t.Fatal("recovery did not use original wallet share", wallet)
	}
	var order store.CommerceOrder
	db.First(&order, id)
	if order.Status != "active" || order.WalletPaid != 400 || order.PaymentMethod != "cryptomus+wallet" {
		t.Fatal(order)
	}
	var receipts int64
	db.Model(&store.PaymentReceipt{}).Where("attempt_id=?", attempt.ID).Count(&receipts)
	if receipts != 1 {
		t.Fatal("recovery created duplicate receipt")
	}
	date := time.Now().UTC().Format("2006-01-02")
	r, err := f.app.Store.Finance(ctx, date, date)
	if err != nil || r.Totals.ManualReceipts != 0 || r.Totals.ExternalReceipts != 600 || r.Totals.ProductPayments != 1000 {
		t.Fatal(r, err)
	}
}
