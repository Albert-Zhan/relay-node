package httpapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
)

func TestGiftCardsIssueRedeemAndPrivacy(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "gift-alice@example.com")
	bob, b := commercePerson(t, f, "gift-bob@example.com")
	input := map[string]any{"amount": 750, "count": 3, "request_id": "gift-issue-0001", "note": "Support giveaway"}
	issued := responseMap(t, f.request("POST", "/api/admin/gift-card-batches", input, nil), 201)
	batch := issued["batch"].(map[string]any)
	batchID := uint64(batch["id"].(float64))
	codes := issued["codes"].([]any)
	if len(codes) != 3 || issued["replay"] != false {
		t.Fatal("codes not generated")
	}
	repeat := responseMap(t, f.request("POST", "/api/admin/gift-card-batches", input, nil), 201)
	if repeat["replay"] != true || len(repeat["codes"].([]any)) != 0 || repeat["batch"].(map[string]any)["id"] != batch["id"] {
		t.Fatal("generation retry leaked codes or generated another batch")
	}
	changed := map[string]any{"amount": 751, "count": 3, "request_id": "gift-issue-0001", "note": "Support giveaway"}
	responseMap(t, f.request("POST", "/api/admin/gift-card-batches", changed, nil), 409)
	responseMap(t, alice.request("POST", "/api/admin/gift-card-batches", input, nil), 401)
	listing := responseMap(t, f.request("GET", fmt.Sprintf("/api/admin/gift-cards?batch_id=%d", batchID), nil, nil), 200)
	serialized, _ := json.Marshal(listing)
	for _, code := range codes {
		if strings.Contains(string(serialized), code.(string)) {
			t.Fatal("listing exposed a complete code")
		}
	}
	if strings.Contains(string(serialized), "code_hash") || listing["total"] != float64(3) {
		t.Fatal("listing exposed digests or omitted cards")
	}
	responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": codes[0]}, map[string]string{"X-CSRF-Token": ""}), 403)
	credited := responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": " \n" + strings.ToLower(codes[0].(string)) + "\t"}, nil), 200)
	if credited["amount"] != float64(750) || credited["balance"] != float64(750) || credited["already_redeemed"] != false {
		t.Fatal(credited)
	}
	retry := responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": codes[0]}, nil), 200)
	if retry["already_redeemed"] != true || retry["balance"] != float64(750) {
		t.Fatal("duplicate redemption credited again")
	}
	responseMap(t, bob.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": codes[0]}, nil), 409)
	for _, tc := range []struct {
		client portalClient
		other  uint64
		total  float64
	}{{alice, b.UserID, 1}, {bob, a.UserID, 0}} {
		history := responseMap(t, tc.client.request("GET", fmt.Sprintf("/api/user/gift-cards?user_id=%d", tc.other), nil, nil), 200)
		if history["total"] != tc.total {
			t.Fatal("redemption history isolation failed")
		}
	}
	var card store.GiftCard
	f.app.Store.DB.First(&card, "batch_id = ? AND status = 'active'", batchID)
	path := fmt.Sprintf("/api/admin/gift-cards/%d/disable", card.ID)
	responseMap(t, f.request("POST", path, map[string]any{"note": "Lost code", "confirm": false}, nil), 400)
	for range 2 {
		responseMap(t, f.request("POST", path, map[string]any{"note": "Lost code", "confirm": true}, nil), 200)
	}
	for range 2 {
		responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/gift-card-batches/%d/disable", batchID), map[string]any{"note": "Batch retired", "confirm": true}, nil), 200)
	}
	responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": codes[1]}, nil), 409)
	responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": codes[0]}, nil), 200)
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/gift-cards/%d/disable", uint64(credited["id"].(float64))), map[string]any{"note": "Cannot reverse credit", "confirm": true}, nil), 409)
	var entries, redemptions, disableAudits int64
	f.app.Store.DB.Model(&store.WalletEntry{}).Where("reference LIKE 'gift:%'").Count(&entries)
	f.app.Store.DB.Model(&store.GiftCard{}).Where("status = 'redeemed'").Count(&redemptions)
	f.app.Store.DB.Model(&store.Audit{}).Where("action = 'commerce.gift_disable'").Count(&disableAudits)
	if entries != 1 || redemptions != 1 || disableAudits != 1 {
		t.Fatal("repeated operations duplicated ledger or audit", entries, redemptions, disableAudits)
	}
	day := time.Now().UTC().Format("2006-01-02")
	finance, err := f.app.Store.Finance(context.Background(), day, day)
	if err != nil || finance.Totals.GiftRedemptions != 750 || finance.Lifetime.Gateway != 0 || finance.Lifetime.Manual != 0 || finance.Totals.Topups != 0 || finance.Totals.ProductPayments != 0 {
		t.Fatal("gift credit incorrectly counted as cash or a sale", finance, err)
	}
	csv := f.request("GET", "/api/admin/finance/export?from="+day+"&to="+day, nil, nil)
	if csv.Code != 200 || !strings.Contains(csv.Body.String(), "充值码兑换(元)") || !strings.Contains(csv.Body.String(), "7.50") {
		t.Fatal("gift credit missing from finance CSV")
	}
}

func TestGiftCardsConcurrentRedemptionAndRollback(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "gift-race-a@example.com")
	_, b := commercePerson(t, f, "gift-race-b@example.com")
	ctx := context.Background()
	now := time.Now().UTC()
	s := f.app.Store
	issued, err := s.GenerateGiftCards(ctx, store.GiftCardInput{RequestID: "gift-race-0001", Amount: 800, Count: 2}, 1, "test", now)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 16)
	for i := range 16 {
		account := a
		if i%2 != 0 {
			account = b
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.RedeemGiftCard(ctx, account.UserID, account.SessionVersion, issued.Codes[0], "test", now)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	var success int
	for err := range results {
		if err == nil {
			success++
		} else {
			var business *store.CommerceError
			if !errors.As(err, &business) {
				t.Fatal(err)
			}
		}
	}
	if success != 8 {
		t.Fatal("exactly one account must own all successful retries", success)
	}
	var total, entries, audits int64
	s.DB.Model(&store.Wallet{}).Select("COALESCE(SUM(balance),0)").Scan(&total)
	s.DB.Model(&store.WalletEntry{}).Where("reference LIKE 'gift:%'").Count(&entries)
	s.DB.Model(&store.Audit{}).Where("action = 'commerce.gift_redeem'").Count(&audits)
	if total != 800 || entries != 1 || audits != 1 {
		t.Fatal("concurrent duplicate credit", total, entries, audits)
	}
	var wallet store.Wallet
	s.DB.Where("user_id = ?", a.UserID).FirstOrCreate(&wallet, store.Wallet{UserID: a.UserID})
	if err := s.AdjustWallet(ctx, a.UserID, store.MaxMoney-wallet.Balance, "Set limit", "gift-limit-0001", 1, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemGiftCard(ctx, a.UserID, a.SessionVersion, issued.Codes[1], "test", now); err == nil {
		t.Fatal("overflow accepted")
	}
	var active int64
	s.DB.Model(&store.GiftCard{}).Where("batch_id = ? AND status = 'active'", issued.Batch.ID).Count(&active)
	if active != 1 {
		t.Fatal("failed wallet update consumed the card")
	}
	if err := s.AdjustWallet(ctx, a.UserID, -800, "Make room", "gift-limit-0002", 1, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemGiftCard(ctx, a.UserID, a.SessionVersion+1, issued.Codes[1], "test", now); !errors.Is(err, store.ErrPortalPassword) {
		t.Fatal("stale login accepted", err)
	}
	credit, err := s.RedeemGiftCard(ctx, a.UserID, a.SessionVersion, issued.Codes[1], "test", now)
	if err != nil || credit.Balance != store.MaxMoney {
		t.Fatal("rolled-back card could not be redeemed", credit, err)
	}
}

func TestGiftCardGenerationAndRevocationRace(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "gift-batch-race@example.com")
	s, ctx, now := f.app.Store, context.Background(), time.Now().UTC()
	input := store.GiftCardInput{RequestID: "gift-batch-race-0001", Amount: 123, Count: 8}
	type generation struct {
		result store.GeneratedGiftCards
		err    error
	}
	results := make(chan generation, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.GenerateGiftCards(ctx, input, 1, "test", now)
			results <- generation{result, err}
		}()
	}
	wg.Wait()
	close(results)
	var issued store.GeneratedGiftCards
	var generations int
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if len(r.result.Codes) > 0 {
			generations++
			issued = r.result
		}
	}
	if generations != 1 || len(issued.Codes) != 8 {
		t.Fatal("concurrent generation duplicated batches", generations)
	}
	errCh := make(chan error, 9)
	for _, code := range issued.Codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.RedeemGiftCard(ctx, a.UserID, a.SessionVersion, code, "test", now)
			errCh <- err
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		errCh <- s.DisableGiftCards(ctx, issued.Batch.ID, true, 1, "Stop batch", "test", now)
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		var business *store.CommerceError
		if err != nil && !errors.As(err, &business) {
			t.Fatal(err)
		}
	}
	var active, redeemed, total, entries int64
	s.DB.Model(&store.GiftCard{}).Where("status = 'active'").Count(&active)
	s.DB.Model(&store.GiftCard{}).Where("status = 'redeemed'").Count(&redeemed)
	s.DB.Model(&store.Wallet{}).Select("COALESCE(SUM(balance),0)").Scan(&total)
	s.DB.Model(&store.WalletEntry{}).Where("reference LIKE 'gift:%'").Count(&entries)
	if active != 0 || total != redeemed*123 || entries != redeemed {
		t.Fatal("revocation race violated atomic credit", active, redeemed, total, entries)
	}
}

func TestGiftCardExpiryValidationAndRateLimit(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "gift-limits@example.com")
	s, ctx, now := f.app.Store, context.Background(), time.Now().UTC()
	past := now.Add(-time.Hour)
	for i, in := range []store.GiftCardInput{{Amount: 0, Count: 1}, {Amount: 1, Count: 1001}, {Amount: store.MaxMoney, Count: 2}, {Amount: 1, Count: 1, ExpiresAt: &past}} {
		in.RequestID = fmt.Sprintf("gift-invalid-%d", i)
		if _, err := s.GenerateGiftCards(ctx, in, 1, "test", now); err == nil {
			t.Fatal("invalid batch accepted", i)
		}
	}
	var batches int64
	s.DB.Model(&store.GiftCardBatch{}).Count(&batches)
	if batches != 0 {
		t.Fatal("failed generation left batches")
	}
	expiry := now.Add(time.Minute)
	issued, err := s.GenerateGiftCards(ctx, store.GiftCardInput{RequestID: "gift-expiry-0001", Amount: 500, Count: 1, ExpiresAt: &expiry}, 1, "test", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemGiftCard(ctx, a.UserID, a.SessionVersion, issued.Codes[0], "test", expiry); err == nil {
		t.Fatal("expiry boundary accepted")
	}
	if err := s.DB.Model(&store.PortalAccount{}).Where("user_id = ?", a.UserID).Update("disabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemGiftCard(ctx, a.UserID, a.SessionVersion, issued.Codes[0], "test", now); !errors.Is(err, store.ErrPortalPassword) {
		t.Fatal("disabled portal account redeemed", err)
	}
	s.DB.Model(&store.PortalAccount{}).Where("user_id = ?", a.UserID).Update("disabled", false)
	for range 10 {
		responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": "unknown-code"}, nil), 409)
	}
	responseMap(t, alice.request("POST", "/api/user/gift-cards/redeem", map[string]any{"code": issued.Codes[0]}, nil), 429)
}
