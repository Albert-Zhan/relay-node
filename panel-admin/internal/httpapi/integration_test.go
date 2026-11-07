package httpapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	mysql "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// Uses an isolated temporary database and Redis prefix; never flushes shared data.
func TestIntegration(t *testing.T) {
	dsn, redisURL := os.Getenv("PANEL_TEST_MYSQL_DSN"), os.Getenv("PANEL_TEST_REDIS_URL")
	if dsn == "" || redisURL == "" {
		t.Skip("set PANEL_TEST_MYSQL_DSN and PANEL_TEST_REDIS_URL for real database integration")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DBName = ""
	root, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	dbName := fmt.Sprintf("panel_test_%d", time.Now().UnixNano())
	if _, err = root.Exec("CREATE DATABASE " + dbName + " CHARACTER SET utf8mb4"); err != nil {
		t.Fatal(err)
	}
	defer root.Exec("DROP DATABASE " + dbName)
	cfg.DBName = dbName
	key := bytes.Repeat([]byte{33}, 32)
	db, err := store.Open(cfg.FormatDSN(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Bootstrap("admin", "integration-password"); err != nil {
		t.Fatal(err)
	}
	// Restart migration is idempotent; changing the encryption key must fail.
	again, err := store.Open(cfg.FormatDSN(), key)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	wrong, err := store.Open(cfg.FormatDSN(), bytes.Repeat([]byte{22}, 32))
	if err == nil {
		wrong.Close()
		t.Fatal("wrong master key accepted")
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	r := redis.NewClient(options)
	defer r.Close()
	prefix := dbName
	defer func() {
		keys, _ := r.Keys(context.Background(), prefix+":*").Result()
		if len(keys) > 0 {
			r.Del(context.Background(), keys...)
		}
	}()
	app, err := New(config.Config{PublicURL: "http://panel.test", RedisPrefix: prefix}, db, r)
	if err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	var csrf string
	request := func(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.MarshalWrite(&buf, body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.RemoteAddr = "192.0.2.10:1234"
		if strings.HasPrefix(path, "/api/node/") {
			req.TLS = &tls.ConnectionState{}
		}
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		out := httptest.NewRecorder()
		app.Router.ServeHTTP(out, req)
		return out
	}
	check := func(w *httptest.ResponseRecorder, code int) map[string]any {
		t.Helper()
		if w.Code != code {
			t.Fatalf("status %d want %d: %s", w.Code, code, w.Body.String())
		}
		var v map[string]any
		if w.Body.Len() > 0 {
			if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	check(request("GET", "/api/admin/nodes", nil, nil), 401)
	login := request("POST", "/api/admin/login", map[string]string{"name": "admin", "password": "integration-password"}, map[string]string{"Origin": "http://panel.test"})
	v := check(login, 200)
	csrf = v["csrf_token"].(string)
	cookie = login.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	check(request("POST", "/api/admin/nodes", map[string]any{}, map[string]string{"X-CSRF-Token": ""}), 403)
	check(request("POST", "/api/admin/nodes", map[string]any{}, map[string]string{"Origin": "https://evil.test"}), 403)
	check(request("POST", "/api/admin/nodes", map[string]any{"unknown": 1}, nil), 400)
	nodeBody := map[string]any{"name": "Node One", "address": "example.com", "protocol": "vmess", "enabled": true, "traffic_rate": 1.5, "allowed_ips": []string{"192.0.2.10"}, "settings": map[string]any{"port": 12345, "transport": "ws", "path": "/test"}}
	v = check(request("POST", "/api/admin/nodes", nodeBody, nil), 200)
	nid := uint64(v["id"].(float64))
	np := fmt.Sprintf("/api/admin/nodes/%d", nid)
	v = check(request("GET", np, nil, nil), 200)
	nodeKey := v["api_key"].(string)
	nodePath := func(path string) string { return fmt.Sprintf("/mod_mu/%s?node_id=%d&key=%s", path, nid, nodeKey) }
	check(request("GET", fmt.Sprintf("/mod_mu/nodes/%d/info?key=%s", nid+1, nodeKey), nil, nil), 403)
	check(request("GET", fmt.Sprintf("/mod_mu/nodes/%d/info?key=bad", nid), nil, nil), 401)
	// Forwarded headers are ignored unless the proxy is explicitly trusted.
	req := httptest.NewRequest("GET", nodePath(fmt.Sprintf("nodes/%d/info", nid)), nil)
	req.RemoteAddr = "198.51.100.9:80"
	req.Header.Set("X-Forwarded-For", "192.0.2.10")
	out := httptest.NewRecorder()
	app.Router.ServeHTTP(out, req)
	check(out, 401)
	info := request("GET", nodePath(fmt.Sprintf("nodes/%d/info", nid)), nil, nil)
	v = check(info, 200)
	if v["data"].(map[string]any)["sort"] != float64(11) {
		t.Fatal(v)
	}
	check(request("GET", nodePath(fmt.Sprintf("nodes/%d/info", nid)), nil, map[string]string{"If-None-Match": info.Header().Get("ETag")}), 304)
	userBody := map[string]any{"name": "Test User", "enabled": true, "quota": 1000, "speed_limit": 5, "ip_limit": 2, "node_ids": []uint64{nid}}
	v = check(request("POST", "/api/admin/users", userBody, nil), 200)
	uid := uint64(v["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", uid)

	// Audit rule CRUD, per-node delivery, ETag, validation and retry deduplication.
	ruleBody := map[string]any{"name": "Block test", "match_type": "domain_suffix", "value": "example.org", "action": "block", "enabled": true, "node_id": nid}
	ruleDetail := check(request("POST", "/api/admin/detection/rules", ruleBody, nil), 200)
	rid := uint64(ruleDetail["id"].(float64))
	rp := fmt.Sprintf("/api/admin/detection/rules/%d", rid)
	check(request("POST", "/api/admin/detection/rules", map[string]any{"name": "Bad", "match_type": "regex", "value": "", "action": "block", "enabled": true}, nil), 400)
	feed := nodePath("func/detect_rules") + "&audit_version=1"
	feedOut := request("GET", feed, nil, nil)
	check(feedOut, 200)
	if !strings.Contains(feedOut.Body.String(), "example.org") {
		t.Fatal("rule not delivered")
	}
	check(request("GET", feed, nil, map[string]string{"If-None-Match": feedOut.Header().Get("ETag")}), 304)
	legacy := check(request("GET", nodePath("func/detect_rules"), nil, nil), 200)
	if len(legacy["data"].([]any)) != 0 {
		t.Fatal("structured rule leaked to legacy client")
	}
	wrongNode := strings.Replace(feed, fmt.Sprintf("node_id=%d", nid), fmt.Sprintf("node_id=%d", nid+1), 1)
	check(request("GET", wrongNode, nil, nil), 403)
	check(request("POST", "/api/admin/detection/test", map[string]any{"match_type": "domain_suffix", "value": "example.org", "action": "block", "destination": "tcp:sub.example.org:443"}, nil), 200)
	hit := map[string]any{"list_id": rid, "user_id": uid, "event_id": "12345678-1234-4321-8123-123456789abc", "destination": "tcp:sub.example.org:443", "action": "block", "count": 3, "first_seen": time.Now().Unix(), "last_seen": time.Now().Unix()}
	report := map[string]any{"data": []any{hit}}
	check(request("POST", nodePath("users/detectlog"), report, nil), 200)
	check(request("POST", nodePath("users/detectlog"), report, nil), 200)
	logsPath := fmt.Sprintf("/api/admin/detection/logs?node_id=%d&user_id=%d", nid, uid)
	logsView := check(request("GET", logsPath, nil, nil), 200)
	if logsView["total"] != float64(1) || logsView["items"].([]any)[0].(map[string]any)["count"] != float64(3) {
		t.Fatal("hit retry counted twice", logsView)
	}
	ruleBody["enabled"] = false
	check(request("PUT", rp, ruleBody, nil), 200)
	nextFeed := request("GET", feed, nil, map[string]string{"If-None-Match": feedOut.Header().Get("ETag")})
	v = check(nextFeed, 200)
	if len(v["data"].([]any)) != 0 {
		t.Fatal("disabled rule retained")
	}
	// Soft deletion keeps late reports and historic rule names valid.
	check(request("DELETE", rp, nil, nil), 200)
	hit["event_id"] = "22345678-1234-4321-8123-123456789abc"
	check(request("POST", nodePath("users/detectlog"), report, nil), 200)
	db.DB.Model(&store.DetectionLog{}).Where("node_id = ?", nid).Update("created_at", time.Now().AddDate(0, 0, -40))
	cleaned := check(request("POST", "/api/admin/detection/logs/cleanup", map[string]any{"days": 30}, nil), 200)
	if cleaned["deleted"] != float64(2) {
		t.Fatal("cleanup did not remove old rows", cleaned)
	}

	// Retention must not resurrect events when an ACK is lost before cleanup.
	check(request("POST", nodePath("users/detectlog"), report, nil), 200)
	replayView := check(request("GET", logsPath, nil, nil), 200)
	if replayView["total"] != float64(0) {
		t.Fatal("cleaned event resurrected")
	}
	hit["count"] = 4
	check(request("POST", nodePath("users/detectlog"), report, nil), 409)
	hit["count"] = 3
	// Query cost stays bounded for a full 200-event request.
	type queryKey struct{}
	var queryCount atomic.Int32
	callbackName := "test-audit-batch-queries"
	if err := db.DB.Callback().Query().After("gorm:query").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Context.Value(queryKey{}) == true {
			queryCount.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer db.DB.Callback().Query().Remove(callbackName)
	events := make([]store.DetectionEvent, 200)
	eventNow := time.Now().UTC()
	for i := range events {
		events[i] = store.DetectionEvent{RuleID: rid, UserID: uid, EventID: newDetectionID(), Destination: "tcp:batch.example.org:443", Action: "block", Count: 1, FirstSeen: eventNow.Unix(), LastSeen: eventNow.Unix()}
	}
	if err := db.ApplyDetection(context.WithValue(context.Background(), queryKey{}, true), nid, events, eventNow); err != nil {
		t.Fatal(err)
	}
	if queryCount.Load() > 8 {
		t.Fatalf("audit lookup count scales per event: %d", queryCount.Load())
	}
	// Concurrent replays use the receipt ledger and cannot duplicate logs.
	var auditWG sync.WaitGroup
	auditErrors := make(chan error, 4)
	for range 4 {
		auditWG.Add(1)
		go func() {
			defer auditWG.Done()
			auditErrors <- db.ApplyDetection(context.Background(), nid, events, eventNow)
		}()
	}
	auditWG.Wait()
	close(auditErrors)
	for err := range auditErrors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var auditCount int64
	db.DB.Model(&store.DetectionLog{}).Where("node_id = ?", nid).Count(&auditCount)
	if auditCount != 200 {
		t.Fatal("replayed audit duplicated", auditCount)
	}
	// An old pre-migration row has no receipt; cleanup must seed one first.
	legacyID := newDetectionID()
	legacyRow := store.DetectionLog{NodeID: nid, UserID: uid, RuleID: rid, EventID: legacyID, RuleName: "Old rule", Destination: "tcp:old.example.org:443", Action: "block", Count: 1, FirstSeen: eventNow, LastSeen: eventNow, CreatedAt: eventNow.AddDate(0, 0, -40)}
	if err := db.DB.Create(&legacyRow).Error; err != nil {
		t.Fatal(err)
	}
	db.DB.Model(&store.DetectionLog{}).Where("node_id = ?", nid).Update("created_at", eventNow.AddDate(0, 0, -40))
	recent := events[0]
	recent.EventID = newDetectionID()
	if err := db.ApplyDetection(context.Background(), nid, []store.DetectionEvent{recent}, eventNow); err != nil {
		t.Fatal(err)
	}
	policyPath := "/api/admin/detection/retention"
	policyView := check(request("GET", policyPath, nil, nil), 200)
	if policyView["enabled"] != false {
		t.Fatal("retention enabled by default")
	}
	check(request("PUT", policyPath, map[string]any{"enabled": true, "keep_days": 0, "batch_size": 100, "interval_minutes": 60}, nil), 400)
	check(request("PUT", policyPath, map[string]any{"enabled": true, "keep_days": 30, "batch_size": 100, "interval_minutes": 60}, nil), 200)
	ranCount := atomic.Int32{}
	cleanupErrors := make(chan error, 2)
	var cleanupWG sync.WaitGroup
	for range 2 {
		cleanupWG.Add(1)
		go func() {
			defer cleanupWG.Done()
			ran, e := db.RunDetectionRetention(context.Background(), eventNow.Add(time.Second))
			if ran {
				ranCount.Add(1)
			}
			cleanupErrors <- e
		}()
	}
	cleanupWG.Wait()
	close(cleanupErrors)
	for err := range cleanupErrors {
		if err != nil {
			t.Fatal(err)
		}
	}
	if ranCount.Load() != 1 {
		t.Fatal("retention replicas repeated a due run", ranCount.Load())
	}
	policyView = check(request("GET", policyPath, nil, nil), 200)
	if policyView["last_deleted"] != float64(100) {
		t.Fatal("cleanup batch limit ignored", policyView)
	}
	if _, err := db.RunDetectionRetention(context.Background(), eventNow.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RunDetectionRetention(context.Background(), eventNow.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	policyView = check(request("GET", policyPath, nil, nil), 200)
	if policyView["total_deleted"] != float64(201) {
		t.Fatal(policyView)
	}
	replayOld := store.DetectionEvent{RuleID: rid, UserID: uid, EventID: legacyID, Destination: legacyRow.Destination, Action: "block", Count: 1, FirstSeen: eventNow.Unix(), LastSeen: eventNow.Unix()}
	if err := db.ApplyDetection(context.Background(), nid, []store.DetectionEvent{replayOld}, eventNow); err != nil {
		t.Fatal(err)
	}
	db.DB.Model(&store.DetectionLog{}).Where("node_id = ?", nid).Count(&auditCount)
	if auditCount != 1 {
		t.Fatal("cleanup removed recent row or replay resurrected old row", auditCount)
	}
	check(request("PUT", policyPath, map[string]any{"enabled": false, "keep_days": 30, "batch_size": 100, "interval_minutes": 60}, nil), 200)
	if ran, err := db.RunDetectionRetention(context.Background(), eventNow.Add(24*time.Hour)); err != nil || ran {
		t.Fatal("disabled retention ran", ran, err)
	}
	// New traffic transport: atomic receipt + accounting, hash conflict and concurrent replay.
	batchID := "32345678-1234-4321-8123-123456789abc"
	batch := map[string]any{"batch_id": batchID, "data": []store.Traffic{{UserID: uid, Upload: 2}}}
	auth := map[string]string{"Authorization": "Bearer " + nodeKey}
	check(request("POST", "/api/node/v1/traffic", batch, nil), 401)
	check(request("POST", "/api/node/v1/traffic", batch, auth), 200)
	check(request("POST", "/api/node/v1/traffic", batch, auth), 200)
	var charged store.User
	db.DB.First(&charged, uid)
	if charged.Upload != 3 {
		t.Fatal("idempotent batch double-billed", charged.Upload)
	}
	batch["data"] = []store.Traffic{{UserID: uid, Upload: 3}}
	check(request("POST", "/api/node/v1/traffic", batch, auth), 409)
	var concurrent sync.WaitGroup
	batchErrors := make(chan error, 8)
	for range 8 {
		concurrent.Add(1)
		go func() {
			defer concurrent.Done()
			batchErrors <- db.ApplyTrafficBatch(context.Background(), nid, "42345678-1234-4321-8123-123456789abc", []store.Traffic{{UserID: uid, Upload: 1}})
		}()
	}
	concurrent.Wait()
	close(batchErrors)
	for e := range batchErrors {
		if e != nil {
			t.Fatal(e)
		}
	}
	db.DB.First(&charged, uid)
	if charged.Upload != 5 {
		t.Fatal("concurrent batch double-billed", charged.Upload)
	}
	if err := db.ApplyTrafficBatch(context.Background(), nid, "52345678-1234-4321-8123-123456789abc", []store.Traffic{{UserID: uid, Upload: 1}}); err != nil {
		t.Fatal(err)
	}
	db.DB.First(&charged, uid)
	if charged.Upload != 6 {
		t.Fatal("billing carry not retained", charged.Upload)
	}
	if err := db.ApplyTrafficBatch(context.Background(), nid, "62345678-1234-4321-8123-123456789abc", []store.Traffic{{UserID: uid, Upload: 1}, {UserID: uid + 999, Upload: 1}}); err == nil {
		t.Fatal("unassigned user accepted")
	}
	var receipts int64
	db.DB.Model(&store.TrafficReceipt{}).Where("node_id = ? AND batch_id = ?", nid, "62345678-1234-4321-8123-123456789abc").Count(&receipts)
	if receipts != 0 {
		t.Fatal("failed batch receipt persisted")
	}
	// Reset just the fixture accounting, including carry, for existing billing assertions.
	db.DB.Model(&store.User{}).Where("id = ?", uid).Updates(map[string]any{"upload": 0, "download": 0})
	db.DB.Model(&store.Node{}).Where("id = ?", nid).Updates(map[string]any{"upload": 0, "download": 0})
	db.DB.Where("node_id = ?", nid).Delete(&store.TrafficRemainder{})
	db.DB.Where("node_id = ?", nid).Delete(&store.DailyUsage{})
	// Runtime ACKs are separate from fetching a node configuration.
	desired := check(request("GET", np, nil, nil), 200)["node"].(map[string]any)
	runtimeBody := map[string]any{"observed_at": time.Now().Unix(), "state": "running", "listener_ready": true, "applied_config_revision": desired["desired_config_revision"], "applied_rules_revision": desired["desired_rules_revision"], "xrayr_version": "test", "core_version": "test", "report_interval": 1, "pending_batches": 2, "pending_bytes": 123, "audit_status_version": 1, "audit_pending_events": 2, "audit_pending_hits": 9, "audit_dropped_total": 7, "audit_last_error": "audit_report_failed"}
	runtimeBody["users_status_version"] = 1
	runtimeBody["applied_users_revision"] = desired["desired_users_revision"]
	check(request("POST", "/api/node/v1/status", runtimeBody, auth), 200)
	verified := check(request("GET", np, nil, nil), 200)["node"].(map[string]any)
	if verified["online"] != true || verified["runtime"].(map[string]any)["pending_bytes"] != float64(123) {
		t.Fatal("runtime not exposed", verified)
	}

	// Desired users revision is the exact ETag served to the node.
	userETag := request("GET", nodePath("users"), nil, nil).Header().Get("ETag")
	if strings.Trim(userETag, "\"") != desired["desired_users_revision"] {
		t.Fatal("users revision differs from wire ETag")
	}
	if verified["runtime"].(map[string]any)["applied_users_revision"] != desired["desired_users_revision"] {
		t.Fatal("applied users revision missing")
	}
	summary := check(request("GET", "/api/admin/dashboard", nil, nil), 200)
	if summary["online_nodes"] != float64(1) || summary["listening_nodes"] != float64(1) {
		t.Fatal("online summary", summary)
	}
	db.DB.Model(&store.Node{}).Where("id = ?", nid).Updates(map[string]any{"traffic_limit": 10, "upload": 10})
	exhausted := check(request("GET", np, nil, nil), 200)["node"].(map[string]any)
	summary = check(request("GET", "/api/admin/dashboard", nil, nil), 200)
	if exhausted["online"] != false || exhausted["listening"] != true || summary["online_nodes"] != float64(0) || summary["listening_nodes"] != float64(1) {
		t.Fatal("quota/listener metrics disagree", exhausted, summary)
	}
	db.DB.Model(&store.Node{}).Where("id = ?", nid).Updates(map[string]any{"traffic_limit": 0, "upload": 0})

	auditStatus := check(request("GET", fmt.Sprintf("/api/admin/detection/status?node_id=%d", nid), nil, nil), 200)
	auditItems := auditStatus["items"].([]any)
	if len(auditItems) != 1 || auditItems[0].(map[string]any)["dropped_total"] != float64(7) {
		t.Fatal("audit health not visible", auditStatus)
	}
	oldTime := runtimeBody["observed_at"].(int64)
	runtimeBody["observed_at"] = oldTime - 1
	runtimeBody["state"] = "stopped"
	runtimeBody["listener_ready"] = false
	check(request("POST", "/api/node/v1/status", runtimeBody, auth), 200)
	verified = check(request("GET", np, nil, nil), 200)["node"].(map[string]any)
	if verified["online"] != true {
		t.Fatal("late old status replaced current observation")
	}
	db.DB.Model(&store.NodeRuntime{}).Where("node_id = ?", nid).Update("last_seen_at", time.Now().Add(-time.Hour))
	verified = check(request("GET", np, nil, nil), 200)["node"].(map[string]any)
	if verified["online"] != false || verified["runtime_fresh"] != false {
		t.Fatal("expired runtime treated as online")
	}
	getUsers := func() *httptest.ResponseRecorder { return request("GET", nodePath("users"), nil, nil) }
	users := getUsers()
	v = check(users, 200)
	rows := v["data"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["node_iplimit"] != float64(2) {
		t.Fatal(v)
	}
	userTag := users.Header().Get("ETag")
	check(request("GET", nodePath("users"), nil, map[string]string{"If-None-Match": userTag}), 304)
	check(request("GET", up+"/connections", nil, nil), 200)
	traffic := func(rows []store.Traffic) *httptest.ResponseRecorder {
		return request("POST", nodePath("users/traffic"), map[string]any{"data": rows}, nil)
	}
	check(traffic([]store.Traffic{{UserID: uid, Upload: 100, Download: 200}}), 200)
	var u store.User
	db.DB.First(&u, uid)
	if u.Upload != 150 || u.Download != 300 {
		t.Fatalf("bad billing: %+v", u)
	}
	check(traffic([]store.Traffic{{UserID: uid, Upload: 10}, {UserID: uid + 999, Upload: 20}}), 400)
	db.DB.First(&u, uid)
	if u.Upload != 150 {
		t.Fatal("partial transaction persisted")
	}
	check(traffic([]store.Traffic{{UserID: uid, Upload: -1}}), 400)
	// Concurrent reports must not lose updates.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- db.ApplyTraffic(context.Background(), nid, []store.Traffic{{UserID: uid, Upload: 10, Download: 10}})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	db.DB.First(&u, uid)
	if u.Upload != 270 || u.Download != 420 {
		t.Fatalf("lost report: %+v", u)
	}
	onlineBody := map[string]any{"data": []map[string]any{{"user_id": uid, "ip": "::ffff:203.0.113.2"}, {"user_id": uid, "ip": "203.0.113.2"}}}
	check(request("POST", nodePath("users/aliveip"), onlineBody, nil), 200)
	v = check(request("GET", "/api/admin/online", nil, nil), 200)
	if v["total"] != float64(1) {
		t.Fatalf("IP not canonicalized: %v", v)
	}
	r.ZAdd(context.Background(), prefix+":online", redis.Z{Score: float64(time.Now().Add(-4 * time.Minute).Unix()), Member: fmt.Sprintf("%d/%d/203.0.113.9", nid, uid)})
	v = check(request("GET", "/api/admin/online", nil, nil), 200)
	if v["total"] != float64(1) {
		t.Fatal("expired online IP retained")
	}
	check(traffic([]store.Traffic{{UserID: uid, Download: 300}}), 200)
	v = check(getUsers(), 200)
	if len(v["data"].([]any)) != 0 {
		t.Fatal("quota user not removed")
	}
	check(request("POST", up+"/reset-traffic", map[string]any{}, nil), 200)
	check(request("POST", up+"/reset-traffic", map[string]any{}, nil), 200) // repeated reset is successful even when already zero
	db.DB.Model(&store.User{}).Where("id = ?", uid).Updates(map[string]any{"upload": int64(1<<63 - 10), "download": int64(8)})
	check(traffic([]store.Traffic{{UserID: uid, Upload: 1, Download: 1}}), 400)
	check(request("POST", up+"/reset-traffic", map[string]any{}, nil), 200)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	userBody["expires_at"] = past
	check(request("PUT", up, userBody, nil), 200)
	v = check(getUsers(), 200)
	if len(v["data"].([]any)) != 0 {
		t.Fatal("expired user served")
	}
	delete(userBody, "expires_at")
	check(request("PUT", up, userBody, nil), 200)
	check(request("POST", up+"/rotate-credentials", map[string]any{}, nil), 200)
	changed := getUsers()
	check(changed, 200)
	if changed.Header().Get("ETag") == userTag {
		t.Fatal("credentials not rotated")
	}
	// VLESS/REALITY settings round-trip, derived public exports and ETag changes.
	nodeBody["protocol"] = "vless"
	nodeBody["settings"] = map[string]any{"port": 12345, "transport": "tcp", "security": "reality", "flow": "xtls-rprx-vision", "vless_encryption": true, "server_name": "localhost", "reality": map[string]any{"target": "localhost:443"}}
	check(request("PUT", np, nodeBody, nil), 200)
	detail := check(request("GET", np, nil, nil), 200)["node"].(map[string]any)["settings"].(map[string]any)
	real := detail["reality"].(map[string]any)
	privateKey := real["private_key"].(string)
	publicKey := real["public_key"].(string)
	seed := detail["vless_private_key"].(string)
	exported := request("GET", up+"/connections", nil, nil)
	check(exported, 200)
	if strings.Contains(exported.Body.String(), privateKey) || strings.Contains(exported.Body.String(), seed) || !strings.Contains(exported.Body.String(), publicKey) {
		t.Fatal("VLESS client export secret boundary failed")
	}
	listing := request("GET", "/api/admin/nodes", nil, nil)
	check(listing, 200)
	if strings.Contains(listing.Body.String(), privateKey) || strings.Contains(listing.Body.String(), seed) || strings.Contains(listing.Body.String(), "private_key") {
		t.Fatal("VLESS private key leaked in node list")
	}
	configPath := nodePath(fmt.Sprintf("nodes/%d/info", nid))
	current := request("GET", configPath, nil, nil)
	check(current, 200)
	infoTag := current.Header().Get("ETag")
	detail["reality"].(map[string]any)["private_key"] = ""
	nodeBody["settings"] = detail
	check(request("PUT", np, nodeBody, nil), 200)
	updated := request("GET", configPath, nil, map[string]string{"If-None-Match": infoTag})
	check(updated, 200)
	if updated.Header().Get("ETag") == infoTag {
		t.Fatal("REALITY rotation failed to invalidate ETag")
	}
	// Same API, SS2022 master-compatible derived user PSK.
	nodeBody["protocol"] = "ss2022"
	nodeBody["settings"] = map[string]any{"port": 12345}
	check(request("PUT", np, nodeBody, nil), 200)
	v = check(getUsers(), 200)
	if len(v["data"].([]any)) != 1 || v["data"].([]any)[0].(map[string]any)["passwd"] == nil {
		t.Fatal(v)
	}
	check(request("POST", np+"/status", map[string]bool{"enabled": false}, nil), 200)
	v = check(getUsers(), 200)
	if v["msg"] != "Node is not enabled." || v["ret"] != float64(0) {
		t.Fatal("wrong pause contract")
	}
	check(traffic([]store.Traffic{{UserID: uid, Upload: 1}}), 200) // final report while paused
	check(request("POST", np+"/rotate-key", map[string]any{}, nil), 200)
	check(getUsers(), 401)
	v = check(request("GET", np, nil, nil), 200)
	nodeKey = v["api_key"].(string)
	check(request("GET", "/api/admin/dashboard", nil, nil), 200)
	audit := request("GET", "/api/admin/audits?page_size=100", nil, nil)
	check(audit, 200)
	if strings.Contains(audit.Body.String(), nodeKey) || strings.Contains(audit.Body.String(), "integration-password") {
		t.Fatal("secrets leaked into audit")
	}
	list := request("GET", "/api/admin/nodes", nil, nil)
	check(list, 200)
	if strings.Contains(list.Body.String(), "api_key") || strings.Contains(list.Body.String(), "server_key") {
		t.Fatal("secret leaked into list")
	}
	testCertificateIntegration(t, app, request, check)
	check(request("POST", "/api/admin/password", map[string]string{"current": "integration-password", "password": "new-integration-password"}, nil), 200)
	check(request("GET", "/api/admin/session", nil, nil), 401)
}
