package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	mysql "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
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
