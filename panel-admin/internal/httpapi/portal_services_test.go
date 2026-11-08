package httpapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/maintenance"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/redis/go-redis/v9"
)

func TestPortalMFARecoverySessionsAndProfile(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "mfa-alice@example.com")
	other := portalSignIn(t, f, a.Email, portalTestPassword)
	bob, _ := commercePerson(t, f, "mfa-bob@example.com")
	responseMap(t, alice.request("PUT", "/api/user/profile", map[string]any{"name": "Updated Alice", "quota": 999}, nil), 400)
	responseMap(t, alice.request("PUT", "/api/user/profile", map[string]any{"name": "Updated Alice"}, nil), 200)
	responseMap(t, alice.request("POST", "/api/user/security/setup", map[string]any{"password": "wrong"}, nil), 400)
	setup := responseMap(t, alice.request("POST", "/api/user/security/setup", map[string]any{"password": portalTestPassword}, nil), 200)
	key := setup["secret"].(string)
	past, _ := otp.Code(key, time.Now().Unix()/30-1, 6)
	enabled := responseMap(t, alice.request("POST", "/api/user/security/enable", map[string]any{"password": portalTestPassword, "code": past}, nil), 200)
	codes := enabled["recovery_codes"].([]any)
	if len(codes) != 10 {
		t.Fatal(enabled)
	}
	responseMap(t, other.request("GET", "/api/user/session", nil, nil), 401)
	state := responseMap(t, alice.request("GET", "/api/user/security", nil, nil), 200)
	if state["totp_enabled"] != true || state["recovery_remaining"] != float64(10) {
		t.Fatal(state)
	}
	f.app.Store.DB.First(&a, "user_id = ?", a.UserID)
	if strings.Contains(string(a.TOTPCipher), key) {
		t.Fatal("plaintext TOTP secret stored")
	}
	anon := portalClient{f: f}
	challenge := anon.request("POST", "/api/user/login", map[string]any{"email": a.Email, "password": portalTestPassword}, nil)
	if responseMap(t, challenge, 200)["mfa_required"] != true || len(challenge.Result().Cookies()) != 0 {
		t.Fatal("password-only session granted")
	}
	code, _ := otp.Code(key, time.Now().Unix()/30, 6)
	login := anon.request("POST", "/api/user/login", map[string]any{"email": a.Email, "password": portalTestPassword, "code": code}, nil)
	responseMap(t, login, 200)
	responseMap(t, anon.request("POST", "/api/user/login", map[string]any{"email": a.Email, "password": portalTestPassword, "code": code}, nil), 401)
	responseMap(t, anon.request("POST", "/api/user/login", map[string]any{"email": a.Email, "password": portalTestPassword, "code": codes[0]}, nil), 200)
	responseMap(t, anon.request("POST", "/api/user/login", map[string]any{"email": a.Email, "password": portalTestPassword, "code": codes[0]}, nil), 401)
	sessions := responseMap(t, alice.request("GET", "/api/user/sessions", nil, nil), 200)
	if len(sessions["items"].([]any)) != 3 {
		t.Fatal(sessions)
	}
	responseMap(t, alice.request("POST", "/api/user/sessions/revoke", map[string]any{"id": sessionHashForTest(bob)}, nil), 200)
	responseMap(t, bob.request("GET", "/api/user/session", nil, nil), 200)
	responseMap(t, alice.request("POST", "/api/user/sessions/revoke", map[string]any{"id": "others"}, nil), 200)
	recovered := responseMap(t, alice.request("POST", "/api/user/security/recovery", map[string]any{"password": portalTestPassword, "code": codes[1]}, nil), 200)
	fresh := recovered["recovery_codes"].([]any)
	responseMap(t, alice.request("POST", "/api/user/security/disable", map[string]any{"password": portalTestPassword, "code": fresh[0]}, nil), 200)
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/users/%d/mfa/reset", a.UserID), map[string]any{"note": "Verified account ownership and recovery request"}, nil), 200)
	responseMap(t, alice.request("GET", "/api/user/session", nil, nil), 401)
	portalSignIn(t, f, a.Email, portalTestPassword)
}
func sessionHashForTest(p portalClient) string { return secret.Hash(p.cookie.Value) }
func TestPortalConcurrentFactorConsumption(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "concurrent-mfa@example.com")
	setup := responseMap(t, p.request("POST", "/api/user/security/setup", map[string]any{"password": portalTestPassword}, nil), 200)
	key := setup["secret"].(string)
	now := time.Now().UTC()
	past, _ := otp.Code(key, now.Unix()/30-1, 6)
	responseMap(t, p.request("POST", "/api/user/security/enable", map[string]any{"password": portalTestPassword, "code": past}, nil), 200)
	code, _ := otp.Code(key, now.Unix()/30, 6)
	results := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := f.app.Store.PortalLoginFactor(context.Background(), a.UserID, a.SessionVersion, a.PasswordHash, code, now)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	passed := 0
	for err := range results {
		if err == nil {
			passed++
		}
	}
	if passed != 1 {
		t.Fatal("factor replay", passed)
	}
	err := f.app.Store.CreatePortalSession(context.Background(), store.PortalLoginSession{ID: secret.Token(), UserID: a.UserID, SessionVersion: a.SessionVersion, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}, a.MFAVersion, false)
	if err == nil {
		t.Fatal("stale password-only factor proof accepted")
	}
}
func TestSupportOwnershipWorkflowAndPublishedHelp(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "tickets-alice@example.com")
	bob, _ := commercePerson(t, f, "tickets-bob@example.com")
	input := map[string]any{"subject": "Connection issue", "category": "technical", "body": "<script>plain text</script>", "request_id": "ticket-create-001"}
	ticket := responseMap(t, alice.request("POST", "/api/user/tickets", input, nil), 201)
	id := uint64(ticket["id"].(float64))
	again := responseMap(t, alice.request("POST", "/api/user/tickets", input, nil), 201)
	if again["id"] != ticket["id"] {
		t.Fatal("duplicate ticket")
	}
	path := fmt.Sprintf("/api/user/tickets/%d", id)
	responseMap(t, bob.request("GET", path, nil, nil), 404)
	responseMap(t, bob.request("POST", path+"/reply", map[string]any{"body": "forged", "request_id": "forged-reply-001"}, nil), 404)
	responseMap(t, alice.request("POST", path+"/reply", map[string]any{"body": "extra", "request_id": "ticket-reply-001"}, map[string]string{"X-CSRF-Token": ""}), 403)
	reply := map[string]any{"body": "Please update the subscription.", "request_id": "staff-reply-001"}
	for range 2 {
		responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/support/tickets/%d/reply", id), reply, nil), 200)
	}
	detail := responseMap(t, alice.request("GET", path, nil, nil), 200)
	if detail["ticket"].(map[string]any)["status"] != "waiting_user" || len(detail["messages"].([]any)) != 2 {
		t.Fatal(detail)
	}
	responseMap(t, alice.request("POST", path+"/close", map[string]any{}, nil), 200)
	responseMap(t, alice.request("POST", path+"/reply", map[string]any{"body": "closed", "request_id": "closed-reply-001"}, nil), 409)
	responseMap(t, alice.request("POST", path+"/reopen", map[string]any{}, nil), 200)
	responseMap(t, alice.request("POST", path+"/reply", map[string]any{"body": "Retested", "request_id": "user-reply-002"}, nil), 200)
	for i := range 55 {
		if err := f.app.Store.DB.Create(&store.TicketMessage{TicketID: id, SenderKind: "user", SenderID: a.UserID, Body: fmt.Sprintf("History %d", i), RequestID: fmt.Sprintf("history-%08d", i), CreatedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	latest := responseMap(t, alice.request("GET", path, nil, nil), 200)
	messages := latest["messages"].([]any)
	if len(messages) != 50 || latest["has_more"] != true {
		t.Fatal("thread pagination", latest)
	}
	older := responseMap(t, alice.request("GET", fmt.Sprintf("%s?before_id=%d", path, uint64(messages[0].(map[string]any)["id"].(float64))), nil, nil), 200)
	if len(older["messages"].([]any)) != 8 || older["has_more"] != false {
		t.Fatal("older replies missing", older)
	}
	own := responseMap(t, bob.request("GET", fmt.Sprintf("/api/user/tickets?user_id=%d", a.UserID), nil, nil), 200)
	if own["total"] != float64(0) {
		t.Fatal("ticket leakage")
	}
	draft := responseMap(t, f.request("POST", "/api/admin/help", map[string]any{"title": "Private Draft", "category": "Setup", "client_key": "sing-box", "platform": "ios", "body": "draft-only-content", "published": false}, nil), 200)
	responseMap(t, (portalClient{f: f}).request("GET", fmt.Sprintf("/api/public/help/%d", uint64(draft["id"].(float64))), nil, nil), 404)
	public := responseMap(t, (portalClient{f: f}).request("GET", "/api/public/help?q=draft-only-content&client_key=sing-box&platform=ios", nil, nil), 200)
	if public["total"] != float64(0) {
		t.Fatal("draft search leak")
	}
	responseMap(t, f.request("POST", "/api/admin/client-guides", map[string]any{"client_key": "unsafe", "name": "Bad", "platforms": "ios", "format": "singbox", "import_scheme": "sing-box", "download_url": "javascript:alert(1)"}, nil), 409)
}
func TestPortalStatusAndUsageIsolation(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "status-alice@example.com")
	bob, b := commercePerson(t, f, "status-bob@example.com")
	product, price := commercePlan(t, f, "Status Plan", -1)
	var plan store.Product
	f.app.Store.DB.First(&plan, product)
	json.Unmarshal([]byte(plan.NodeIDsJSON), &plan.NodeIDs)
	nodeID := plan.NodeIDs[0]
	order := responseMap(t, alice.request("POST", "/api/user/orders", map[string]any{"kind": "product", "price_id": price, "request_id": "status-plan-001"}, nil), 201)
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/orders/%d/pay", uint64(order["id"].(float64))), map[string]any{"note": "verified test receipt"}, nil), 200)
	now := time.Now().UTC()
	f.app.Store.DB.Create(&store.NodeRuntime{NodeID: nodeID, LastSeenAt: now, State: "running", ListenerReady: true, ReportInterval: 60})
	notice := store.MaintenanceNotice{NodeID: nodeID, Title: "Node maintenance", Body: "Planned change", StartsAt: now.Add(-time.Hour), Enabled: true}
	if err := f.app.Store.SaveMaintenance(context.Background(), &notice, 1, "test"); err != nil {
		t.Fatal(err)
	}
	f.app.Redis.ZAdd(context.Background(), f.app.key(fmt.Sprintf("online-user:%d", a.UserID)), redis.Z{Score: float64(now.Unix()), Member: fmt.Sprintf("%d/%d/198.51.100.9", nodeID, a.UserID)}, redis.Z{Score: float64(now.Unix()), Member: fmt.Sprintf("%d/%d/203.0.113.99", nodeID, b.UserID)})
	status := responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/status?user_id=%d", b.UserID), nil, nil), 200)
	if len(status["nodes"].([]any)) != 1 || len(status["online"].([]any)) != 1 {
		t.Fatal(status)
	}
	raw, _ := json.Marshal(status)
	if strings.Contains(string(raw), "203.0.113.99") || strings.Contains(string(raw), "settings_cipher") {
		t.Fatal("status secret leak")
	}
	other := responseMap(t, bob.request("GET", "/api/user/status", nil, nil), 200)
	if len(other["nodes"].([]any)) != 0 || len(other["maintenance"].([]any)) != 0 {
		t.Fatal("unassigned node leaked")
	}
	day := now.Format(time.DateOnly)
	f.app.Store.DB.Create(&store.DailyUsage{Day: day, NodeID: nodeID, UserID: a.UserID, Upload: 123, Download: 456})
	f.app.Store.DB.Create(&store.DailyUsage{Day: day, NodeID: nodeID, UserID: b.UserID, Upload: 9999, Download: 9999})
	usage := responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/usage?from=%s&to=%s&user_id=%d", day, day, b.UserID), nil, nil), 200)
	if usage["upload"] != float64(123) || usage["download"] != float64(456) {
		t.Fatal(usage)
	}
	responseMap(t, alice.request("GET", "/api/user/usage?from=2020-01-01&to="+day, nil, nil), 400)
	qr := alice.request("GET", "/api/user/subscription/qr?format=mihomo", nil, nil)
	if qr.Code != 404 {
		t.Fatal("missing subscription QR", qr.Code)
	}
	responseMap(t, alice.request("POST", "/api/user/subscription", nil, nil), 200)
	qr = alice.request("GET", "/api/user/subscription/qr?format=mihomo", nil, nil)
	if qr.Code != 200 || qr.Header().Get("Content-Type") != "image/png" {
		t.Fatal(qr.Code)
	}
	before := append([]byte(nil), qr.Body.Bytes()...)
	responseMap(t, alice.request("POST", "/api/user/subscription/rotate", nil, nil), 200)
	rotated := alice.request("GET", "/api/user/subscription/qr?format=mihomo", nil, nil)
	if rotated.Code != 200 || bytes.Equal(before, rotated.Body.Bytes()) {
		t.Fatal("QR did not rotate with subscription")
	}
	if bob.request("GET", fmt.Sprintf("/api/user/connections/%d/qr", nodeID), nil, nil).Code != 404 {
		t.Fatal("foreign node QR exposed")
	}
}

func TestPortalSessionCapAndExpiryRetention(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	p, a := commercePerson(t, f, "session-cap@example.com")
	now := time.Now().UTC()
	for i := range 26 {
		created := now.Add(time.Duration(i) * time.Second)
		err := f.app.Store.CreatePortalSession(context.Background(), store.PortalLoginSession{ID: secret.Token(), UserID: a.UserID, SessionVersion: a.SessionVersion, IP: "192.0.2.90", CreatedAt: created, LastSeenAt: created, ExpiresAt: created.Add(time.Hour)}, a.MFAVersion, false)
		if err != nil {
			t.Fatal(err)
		}
	}
	var active int64
	f.app.Store.DB.Model(&store.PortalLoginSession{}).Where("user_id = ? AND revoked_at IS NULL", a.UserID).Count(&active)
	if active != 25 {
		t.Fatal("session limit", active)
	}
	responseMap(t, p.request("GET", "/api/user/session", nil, nil), 401)
	old := store.PortalLoginSession{ID: secret.Token(), UserID: a.UserID, SessionVersion: 1, CreatedAt: now.AddDate(0, 0, -33), LastSeenAt: now.AddDate(0, 0, -33), ExpiresAt: now.AddDate(0, 0, -32)}
	recent := old
	recent.ID = secret.Token()
	recent.ExpiresAt = now.AddDate(0, 0, -2)
	if err := f.app.Store.DB.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.DB.Create(&recent).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); (&maintenance.Portal{Store: f.app.Store}).Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.After(3 * time.Second)
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		var remaining int64
		f.app.Store.DB.Model(&store.PortalLoginSession{}).Where("id = ?", old.ID).Count(&remaining)
		if remaining == 0 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("session retention did not run")
		case <-poll.C:
		}
	}
	var kept int64
	f.app.Store.DB.Model(&store.PortalLoginSession{}).Where("id = ?", recent.ID).Count(&kept)
	if kept != 1 {
		t.Fatal("recent session metadata deleted")
	}
}
