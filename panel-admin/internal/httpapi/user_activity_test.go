package httpapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

func activityNode(t *testing.T, f *subscriptionFixture, user uint64, name string) uint64 {
	t.Helper()
	n := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": name, "address": "activity.example.com", "protocol": "ss2022", "enabled": true, "traffic_rate": 1, "settings": map[string]any{"port": 443, "method": "2022-blake3-aes-128-gcm"}}, nil), 200)
	id := uint64(n["id"].(float64))
	responseMap(t, f.request("PUT", fmt.Sprintf("/api/admin/users/%d", user), map[string]any{"name": name + " user", "enabled": true, "quota": 1000000, "node_ids": []uint64{id}}, nil), 200)
	return id
}
func TestUserActivityRulesAndHitsAreOwnerScoped(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "activity-alice@example.com")
	_, b := commercePerson(t, f, "activity-bob@example.com")
	an := activityNode(t, f, a.UserID, "Alice node")
	bn := activityNode(t, f, b.UserID, "Bob private node")
	db := f.app.Store.DB
	now := time.Now().UTC()
	rules := []store.DetectionRule{{Name: "Global rule", MatchType: "domain", Value: "example.com", Action: "block", Enabled: true}, {Name: "Alice rule", MatchType: "domain", Value: "alice.test", Action: "log", Enabled: true, NodeID: an}, {Name: "Bob secret rule", MatchType: "domain", Value: "bob.private", Action: "block", Enabled: true, NodeID: bn}, {Name: "Disabled secret rule", MatchType: "domain", Value: "disabled.private", Action: "block", Enabled: false, NodeID: an}}
	if err := db.Create(&rules).Error; err != nil {
		t.Fatal(err)
	}
	logs := []store.DetectionLog{{NodeID: an, UserID: a.UserID, RuleID: rules[0].ID, EventID: secret.UUID(), RuleName: "Global rule", Destination: "tcp:alice.example:443", Action: "block", Count: 2, FirstSeen: now, LastSeen: now, CreatedAt: now}, {NodeID: bn, UserID: b.UserID, RuleID: rules[2].ID, EventID: secret.UUID(), RuleName: "Bob secret rule", Destination: "tcp:bob.private:443", Action: "block", Count: 10, FirstSeen: now, LastSeen: now, CreatedAt: now}}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"rules", "logs"} {
		d := responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/audit/%s?user_id=%d", path, b.UserID), nil, nil), 200)
		raw, _ := json.Marshal(d)
		if strings.Contains(string(raw), "bob.private") || strings.Contains(string(raw), "Bob secret") || strings.Contains(string(raw), "disabled.private") {
			t.Fatal("cross-owner rule or hit leaked")
		}
		want := float64(1)
		if path == "rules" {
			want = 2
		}
		if d["total"] != want {
			t.Fatal(path, d)
		}
	}
	filtered := responseMap(t, alice.request("GET", "/api/user/audit/logs?action=log", nil, nil), 200)
	if filtered["total"] != float64(0) {
		t.Fatal("action filter ignored")
	}
	responseMap(t, alice.request("GET", "/api/user/audit/logs?from=invalid", nil, nil), 400)
	responseMap(t, (portalClient{f: f}).request("GET", "/api/user/audit/logs", nil, nil), 401)
	responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/nodes/%d/billing-policy", bn), nil, nil), 404)
	responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/nodes/%d/billing-policy", an), nil, nil), 200)
}
func TestUserActivitySubscriptionHistoryUsesMySQL(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "history-alice@example.com")
	bob, b := commercePerson(t, f, "history-bob@example.com")
	activityNode(t, f, a.UserID, "History node")
	created := responseMap(t, alice.request("POST", "/api/user/subscription", nil, nil), 200)
	cacheKey := f.app.key(fmt.Sprintf("subscription-log:%d", a.UserID))
	if err := f.app.Redis.LPush(context.Background(), cacheKey, `{"format":"obsolete","ip":"192.0.2.250","status":299,"at":"2026-01-01T00:00:00Z"}`).Err(); err != nil {
		t.Fatal(err)
	}
	empty := responseMap(t, alice.request("GET", "/api/user/subscription", nil, nil), 200)
	if len(empty["recent_requests"].([]any)) != 0 || empty["logs_unavailable"] == true {
		t.Fatal("empty MySQL history fell back to Redis", empty)
	}
	u, err := url.Parse(created["urls"].(map[string]any)["xray"].(string))
	if err != nil {
		t.Fatal(err)
	}
	first := f.request("GET", u.Path, nil, map[string]string{"User-Agent": "sing-box secret-agent"})
	if first.Code != 200 {
		t.Fatal(first.Code, first.Body.String())
	}
	second := f.request("GET", u.Path, nil, map[string]string{"If-None-Match": first.Header().Get("ETag")})
	if second.Code != 304 {
		t.Fatal(second.Code)
	}
	responseMap(t, alice.request("POST", "/api/user/subscription/status", map[string]any{"enabled": false}, nil), 200)
	if f.request("GET", u.Path, nil, nil).Code != 404 {
		t.Fatal("disabled subscription accepted")
	}
	if count, err := f.app.Redis.LLen(context.Background(), cacheKey).Result(); err != nil || count != 1 {
		t.Fatal("subscription access wrote to Redis history", count, err)
	}
	recent := responseMap(t, alice.request("GET", "/api/user/subscription", nil, nil), 200)["recent_requests"].([]any)
	if len(recent) != 3 || recent[0].(map[string]any)["status"] != float64(404) {
		t.Fatal("recent requests did not use MySQL history", recent)
	}
	history := responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/subscription/history?user_id=%d", b.UserID), nil, nil), 200)
	if history["total"] != float64(3) || history["retention_days"] != float64(365) {
		t.Fatal(history)
	}
	raw, _ := json.Marshal(history)
	if strings.Contains(string(raw), strings.TrimPrefix(u.Path, "/sub/")) || strings.Contains(string(raw), "secret-agent") || strings.Contains(string(raw), "/sub/") {
		t.Fatal("credentials or raw user agent leaked into durable logs")
	}
	if responseMap(t, bob.request("GET", fmt.Sprintf("/api/user/subscription/history?user_id=%d", a.UserID), nil, nil), 200)["total"] != float64(0) {
		t.Fatal("history owner isolation failed")
	}
	filtered := responseMap(t, alice.request("GET", "/api/user/subscription/history?status=304", nil, nil), 200)
	if filtered["total"] != float64(1) {
		t.Fatal("response filter ignored")
	}
	responseMap(t, f.request("GET", fmt.Sprintf("/api/admin/users/%d/subscription/history", a.UserID), nil, nil), 200)
	t.Run("database error does not use cached history", func(t *testing.T) {
		const callback = "test:subscription_history_query_error"
		if err := f.app.Store.DB.Callback().Query().Before("gorm:query").Register(callback, func(db *gorm.DB) {
			if db.Statement.Table == "subscription_accesses" {
				db.AddError(errors.New("injected subscription history failure"))
			}
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.app.Store.DB.Callback().Query().Remove(callback) })
		view := responseMap(t, alice.request("GET", "/api/user/subscription", nil, nil), 200)
		if view["logs_unavailable"] != true || len(view["recent_requests"].([]any)) != 0 {
			t.Fatal("history query failure was hidden by cached records", view)
		}
		responseMap(t, alice.request("GET", "/api/user/subscription/history", nil, nil), 503)
	})
	p := responseMap(t, f.request("GET", "/api/admin/activity/settings", nil, nil), 200)
	responseMap(t, f.request("PUT", "/api/admin/activity/settings", map[string]any{"version": p["version"], "subscription_retention_days": 180, "daily_report_hour_utc": 3}, nil), 200)
	responseMap(t, f.request("PUT", "/api/admin/activity/settings", map[string]any{"version": p["version"], "subscription_retention_days": 180, "daily_report_hour_utc": 3}, nil), 409)
	now := time.Now().UTC().Truncate(time.Microsecond)
	old := make([]store.SubscriptionAccess, 1001)
	for i := range old {
		old[i] = store.SubscriptionAccess{UserID: a.UserID, Format: "xray", Status: 200, CreatedAt: now.AddDate(0, 0, -181)}
	}
	if err := f.app.Store.DB.CreateInBatches(&old, 100).Error; err != nil {
		t.Fatal(err)
	}
	boundary := store.SubscriptionAccess{UserID: a.UserID, Format: "xray", Status: 200, CreatedAt: now.AddDate(0, 0, -180)}
	if err := f.app.Store.DB.Create(&boundary).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.CleanupActivityHistory(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	var count int64
	f.app.Store.DB.Model(&store.SubscriptionAccess{}).Where("user_id=?", a.UserID).Count(&count)
	if count != 4 {
		t.Fatal("retention batches or cutoff boundary incorrect", count)
	}
}
func TestUserActivityHistoricalRatesAndTimedBatchIdentity(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "rates-alice@example.com")
	nodeID := activityNode(t, f, a.UserID, "Rates node")
	s, ctx, now := f.app.Store, context.Background(), time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, time.UTC)
	collected := day.Add(time.Hour)
	p, err := s.NodeBillingPolicy(ctx, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	p.Timezone = "UTC"
	p.Periods = []store.RatePeriod{{Days: []int{int(collected.Weekday())}, StartMinute: 0, EndMinute: 120, RateMillis: 500}}
	p.ID, p.EffectiveAt = 0, day.Add(-time.Hour)
	raw, _ := json.Marshal(p.Periods)
	p.PeriodsJSON = string(raw)
	if err = s.DB.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	first, err := s.NodeBillingPolicy(ctx, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	newer := first
	newer.ID, newer.EffectiveAt = 0, day.Add(3*time.Hour)
	newer.BaseRateMillis = 2000
	newer.Periods = []store.RatePeriod{}
	newer.PeriodsJSON = "[]"
	if err = s.DB.Create(&newer).Error; err != nil {
		t.Fatal(err)
	}
	id := secret.UUID()
	rows := []store.Traffic{{UserID: a.UserID, Upload: 1000}}
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.ApplyTrafficBatchAt(ctx, nodeID, id, rows, &collected) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	at := collected.Add(4 * time.Hour)
	if err = s.ApplyTrafficBatchAt(ctx, nodeID, id, rows, &at); !errors.Is(err, store.ErrBatchConflict) {
		t.Fatal("timestamp was not part of receipt identity", err)
	}
	if err = s.ApplyTrafficBatchAt(ctx, nodeID, secret.UUID(), rows, &at); err != nil {
		t.Fatal(err)
	}
	var u store.User
	s.DB.First(&u, a.UserID)
	if u.Upload != 2500 {
		t.Fatal("historical policy ignored or replay billed twice", u.Upload)
	}
	var receipt store.TrafficReceipt
	if err = s.DB.First(&receipt, "node_id=? AND batch_id=?", nodeID, id).Error; err != nil || receipt.RateMillis != 500 || receipt.BillingPolicyID != first.ID {
		t.Fatal(receipt, err)
	}
	usage, err := s.UsageDay(ctx, a.UserID, day.Format(time.DateOnly))
	if err != nil || usage.Upload != 2000 || usage.BilledUpload != 2500 || !usage.BillingComplete {
		t.Fatal("raw and weighted daily accounting", usage, err)
	}
	responseMap(t, alice.request("GET", "/api/user/usage?from="+day.Format(time.DateOnly)+"&to="+day.Format(time.DateOnly), nil, nil), 200)
	current, err := s.NodeBillingPolicy(ctx, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	responseMap(t, f.request("PUT", fmt.Sprintf("/api/admin/nodes/%d/billing-policy", nodeID), map[string]any{"id": first.ID, "base_rate_millis": 1000, "timezone": "UTC", "periods": []store.RatePeriod{}}, nil), 409)
	responseMap(t, f.request("PUT", fmt.Sprintf("/api/admin/nodes/%d/billing-policy", nodeID), map[string]any{"id": current.ID, "base_rate_millis": 1000, "timezone": "UTC", "periods": []store.RatePeriod{{Days: []int{1}, EndMinute: 60, RateMillis: 500}, {Days: []int{1}, EndMinute: 60, RateMillis: 1000}}}, nil), 409)
	var node store.Node
	s.DB.First(&node, nodeID)
	key, _ := s.Box.Open(node.KeyCipher, "node.key.v1")
	post := func(body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if err := json.MarshalWrite(&buf, body); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/node/v1/traffic", &buf)
		req.TLS = &tls.ConnectionState{}
		req.RemoteAddr = "192.0.2.44:1234"
		req.Header.Set("Authorization", "Bearer "+string(key))
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		f.app.Router.ServeHTTP(out, req)
		return out
	}
	responseMap(t, post(map[string]any{"batch_id": secret.UUID(), "data": rows, "collected_at": now.Unix()}), 200)
	responseMap(t, post(map[string]any{"batch_id": secret.UUID(), "data": rows, "collected_at": now.Add(time.Hour).Unix()}), 503)
	current, err = s.NodeBillingPolicy(ctx, nodeID)
	if err != nil {
		t.Fatal(err)
	}
	results = make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.SaveNodeBillingPolicy(ctx, nodeID, current, 1, "test") }()
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else {
			var business *store.CommerceError
			if !errors.As(err, &business) {
				t.Fatal(err)
			}
		}
	}
	if successes != 1 {
		t.Fatal("concurrent policy edits were not serialized by latest version", successes)
	}
}
func TestUserActivityDailyReportsAreOptInAndIdempotent(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "daily-alice@example.com")
	_, b := commercePerson(t, f, "daily-bob@example.com")
	s, ctx := f.app.Store, context.Background()
	now := time.Now().UTC()
	now = time.Date(now.Year(), now.Month(), now.Day(), 5, 0, 0, 0, time.UTC)
	day := now.AddDate(0, 0, -1).Format(time.DateOnly)
	s.DB.Model(&store.User{}).Where("id IN ?", []uint64{a.UserID, b.UserID}).Update("created_at", now.AddDate(0, 0, -3))
	if err := s.DB.Create(&store.DailyUsage{Day: day, NodeID: 1, UserID: a.UserID, Upload: 1000, Download: 500, BilledUpload: 2000, BilledDownload: 1000, BillingComplete: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.ScanUserUsageReports(ctx, now); err != nil || countNotices(t, f, "daily_usage") != 0 {
		t.Fatal("default opt-in ignored", err)
	}
	prefs := store.DefaultNotificationPreferences(a.UserID)
	prefs.DailyUsage = true
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 200)
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); results <- s.ScanUserUsageReports(ctx, now) }()
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if countNotices(t, f, "daily_usage") != 1 {
		t.Fatal("duplicate daily notification")
	}
	var report store.UserUsageReport
	if err := s.DB.First(&report, "user_id=? AND day=?", a.UserID, day).Error; err != nil || report.Upload != 1000 || !report.BillingComplete {
		t.Fatal(report, err)
	}
	var n store.Notification
	s.DB.First(&n, "kind='daily_usage'")
	if !strings.Contains(n.Body, day) || !strings.Contains(n.Body, "生成时快照") {
		t.Fatal("missing report context", n.Body)
	}
	s.DB.Model(&store.DailyUsage{}).Where("user_id=? AND day=?", a.UserID, day).Update("upload", 2000)
	if err := s.ScanUserUsageReports(ctx, now); err != nil || countNotices(t, f, "daily_usage") != 1 {
		t.Fatal("late usage re-sent report", err)
	}
	prefs.DailyUsage = false
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 200)
	if err := s.ScanUserUsageReports(ctx, now.AddDate(0, 0, 1)); err != nil || countNotices(t, f, "daily_usage") != 1 {
		t.Fatal("opt-out ignored", err)
	}
}
func TestUserActivityTelegramPrivateQueriesDoNotLeakOtherUsers(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "bot-query-alice@example.com")
	_, b := commercePerson(t, f, "bot-query-bob@example.com")
	an := activityNode(t, f, a.UserID, "Own node")
	bn := activityNode(t, f, b.UserID, "Other secret node")
	bot := enableTestBot(f)
	s, ctx, now := f.app.Store, context.Background(), time.Now().UTC()
	if err := s.DB.Create(&store.TelegramBinding{UserID: a.UserID, TelegramID: 7001, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	s.DB.Model(&store.PortalLoginSession{}).Where("user_id=?", b.UserID).Update("ip", "203.0.113.88")
	if err := s.DB.Create(&[]store.SubscriptionAccess{{UserID: a.UserID, Client: "sing-box", Format: "sing-box", IP: "192.0.2.44", Status: 200, CreatedAt: now}, {UserID: b.UserID, Client: "Other secret", Format: "xray", IP: "203.0.113.88", Status: 500, CreatedAt: now}}).Error; err != nil {
		t.Fatal(err)
	}
	f.app.Redis.ZAdd(ctx, f.app.key(fmt.Sprintf("online-user:%d", a.UserID)), redis.Z{Score: float64(now.Unix()), Member: fmt.Sprintf("%d/%d/192.0.2.11", an, a.UserID)}, redis.Z{Score: float64(now.Unix()), Member: fmt.Sprintf("%d/%d/203.0.113.88", bn, b.UserID)})
	for i, cmd := range []string{"logins", "online", "subhistory", "usage", "audit", "rates", "status"} {
		update := telegram.Update{ID: int64(1000 + i), Message: &telegram.Message{ID: int64(i + 1), Chat: telegram.Chat{ID: 7001, Type: "private"}, From: &telegram.User{ID: 7001}, Text: "/" + cmd}}
		if err := f.app.Messages.HandleUpdate(ctx, update, "test", now); err != nil {
			t.Fatal(err)
		}
		f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global", f.app.Config.RedisPrefix+":tg:rate:chat:7001")
		if worked, err := f.app.Messages.DeliverOne(ctx, time.Now().UTC().Add(time.Second)); err != nil || !worked {
			t.Fatal(cmd, worked, err)
		}
	}
	if len(bot.Calls) != 7 {
		t.Fatal("missing private queries", len(bot.Calls))
	}
	for _, call := range bot.Calls {
		raw, _ := json.Marshal(call.Input)
		if call.Method != "sendMessage" || strings.Contains(string(raw), "203.0.113.88") || strings.Contains(string(raw), "Other secret") || strings.Contains(string(raw), "/sub/") {
			t.Fatal("private query leaked another user or credential", call)
		}
	}
	s.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Update("disabled", true)
	u := telegram.Update{ID: 2000, Message: &telegram.Message{ID: 100, Chat: telegram.Chat{ID: 7001, Type: "private"}, From: &telegram.User{ID: 7001}, Text: "/subhistory"}}
	if err := f.app.Messages.HandleUpdate(ctx, u, "disabled", now); err != nil {
		t.Fatal(err)
	}
	f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global", f.app.Config.RedisPrefix+":tg:rate:chat:7001")
	if _, err := f.app.Messages.DeliverOne(ctx, time.Now().UTC().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(bot.Calls) != 7 {
		t.Fatal("disabled account received private query data")
	}
}
