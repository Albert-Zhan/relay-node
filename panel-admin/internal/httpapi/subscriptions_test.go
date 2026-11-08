package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	mysql "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
)

type subscriptionFixture struct {
	app    *Server
	cookie *http.Cookie
	csrf   string
}

func subscriptionApp(t *testing.T) *subscriptionFixture {
	t.Helper()
	dsn, redisURL := os.Getenv("PANEL_TEST_MYSQL_DSN"), os.Getenv("PANEL_TEST_REDIS_URL")
	if dsn == "" || redisURL == "" {
		t.Skip("set PANEL_TEST_MYSQL_DSN and PANEL_TEST_REDIS_URL for real subscription integration")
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
	t.Cleanup(func() { root.Close() })
	name := fmt.Sprintf("panel_sub_test_%d", time.Now().UnixNano())
	if _, err = root.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Exec("DROP DATABASE " + name) })
	cfg.DBName = name
	db, err := store.Open(cfg.FormatDSN(), bytes.Repeat([]byte{42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err = db.Bootstrap("admin", "subscription-test-password"); err != nil {
		t.Fatal(err)
	}
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	r := redis.NewClient(options)
	t.Cleanup(func() {
		keys, _ := r.Keys(context.Background(), name+":*").Result()
		if len(keys) > 0 {
			r.Del(context.Background(), keys...)
		}
		r.Close()
	})
	app, err := New(config.Config{PublicURL: "http://panel.test", RedisPrefix: name}, db, r)
	if err != nil {
		t.Fatal(err)
	}
	f := &subscriptionFixture{app: app}
	login := f.request("POST", "/api/admin/login", map[string]string{"name": "admin", "password": "subscription-test-password"}, nil)
	if login.Code != 200 {
		t.Fatal("login failed")
	}
	f.cookie = login.Result().Cookies()[0]
	var result struct {
		CSRF string `json:"csrf_token"`
	}
	if err = json.Unmarshal(login.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	f.csrf = result.CSRF
	return f
}
func (f *subscriptionFixture) request(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		if err := json.MarshalWrite(&buf, body); err != nil {
			panic(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.44:1234"
	if strings.HasPrefix(path, "/api/admin/") && f.cookie != nil {
		req.AddCookie(f.cookie)
		req.Header.Set("X-CSRF-Token", f.csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	out := httptest.NewRecorder()
	f.app.Router.ServeHTTP(out, req)
	return out
}
func responseMap(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	if w.Code != status {
		t.Fatalf("response status %d want %d: %s", w.Code, status, w.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func TestSubscriptionIntegration(t *testing.T) {
	f := subscriptionApp(t)
	ctx := context.Background()
	nodeBody := map[string]any{"name": "Subscription Node", "address": "2001:db8::1", "protocol": "vless", "enabled": true, "traffic_rate": 1, "settings": map[string]any{"port": 443, "public_port": 8443, "security": "reality", "transport": "tcp", "server_name": "sni.example.com", "flow": "xtls-rprx-vision", "reality": map[string]any{"target": "dest.example.com:443"}}}
	result := responseMap(t, f.request("POST", "/api/admin/nodes", nodeBody, nil), 200)
	nid := uint64(result["id"].(float64))
	result = responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Subscriber", "enabled": true, "node_ids": []uint64{nid}}, nil), 200)
	uid := uint64(result["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", uid)
	result = responseMap(t, f.request("GET", up+"/subscription", nil, nil), 200)
	if result["initialized"] != false {
		t.Fatal("GET unexpectedly initialized subscription")
	}
	var count int64
	f.app.Store.DB.Model(&store.UserSubscription{}).Count(&count)
	if count != 0 {
		t.Fatal("GET wrote token")
	}
	result = responseMap(t, f.request("POST", up+"/subscription", nil, map[string]string{"X-CSRF-Token": ""}), 403)
	result = responseMap(t, f.request("POST", up+"/subscription", nil, nil), 200)
	urls := result["urls"].(map[string]any)
	parsed, _ := url.Parse(urls["links"].(string))
	path := parsed.Path
	token := strings.Split(path, "/")[2]
	if !validSubscriptionToken(token) {
		t.Fatal("invalid token")
	}
	var sub store.UserSubscription
	if err := f.app.Store.DB.First(&sub, "user_id = ?", uid).Error; err != nil {
		t.Fatal(err)
	}
	if sub.TokenHash == token || bytes.Contains(sub.TokenCipher, []byte(token)) {
		t.Fatal("plaintext token at rest")
	}
	again := responseMap(t, f.request("POST", up+"/subscription", nil, nil), 200)
	if again["urls"].(map[string]any)["links"] != urls["links"] {
		t.Fatal("idempotent create rotated link")
	}
	links := f.request("GET", path+"?info=0", nil, nil)
	if links.Code != 200 || !strings.HasPrefix(links.Body.String(), "vless://") {
		t.Fatal("public links unavailable")
	}
	u, err := url.Parse(strings.TrimSpace(links.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() != "2001:db8::1" || u.Port() != "8443" || u.Query().Get("security") != "reality" {
		t.Fatal("public client parameters mismatch")
	}
	if !strings.Contains(links.Header().Get("Cache-Control"), "private") || !strings.Contains(links.Header().Get("Subscription-Userinfo"), "total=0") {
		t.Fatal("subscription response headers")
	}
	raw := f.request("GET", "/sub/"+token+"/base64?info=0", nil, nil)
	decoded, err := base64.StdEncoding.DecodeString(raw.Body.String())
	if err != nil || !bytes.Equal(decoded, links.Body.Bytes()) {
		t.Fatal("base64 list mismatch")
	}
	jsonPath := "/sub/" + token + "/xray"
	profiles := f.request("GET", jsonPath, nil, nil)
	var configs []map[string]any
	if err = json.Unmarshal(profiles.Body.Bytes(), &configs); err != nil || len(configs) != 1 || configs[0]["inbounds"] == nil {
		t.Fatal("complete Xray profile missing")
	}
	tag := profiles.Header().Get("ETag")
	if tag == "" || f.request("GET", jsonPath, nil, map[string]string{"If-None-Match": tag}).Code != 304 {
		t.Fatal("conditional request failed")
	}
	if head := f.request("HEAD", jsonPath, nil, nil); head.Code != 200 || head.Body.Len() != 0 {
		t.Fatal("HEAD returned a body")
	}
	responseMap(t, f.request("GET", "/sub/"+token+"/bad-format", nil, nil), 400)
	responseMap(t, f.request("GET", "/sub/not-a-token/xray", nil, nil), 404)
	// Equal boundary and overflow cases must agree across SQL, admin display,
	// admin export and public subscription, even when a cached ETag is supplied.
	for _, tc := range []struct {
		name   string
		values map[string]any
		want   store.AccessState
	}{
		{"disabled", map[string]any{"enabled": false}, store.AccessDisabled},
		{"expired", map[string]any{"expires_at": time.Now().Add(-time.Second)}, store.AccessExpired},
		{"quota", map[string]any{"quota": 100, "upload": 40, "download": 60}, store.AccessQuotaExhausted},
		{"overflow", map[string]any{"quota": int64(math.MaxInt64), "upload": int64(math.MaxInt64 - 1), "download": int64(4)}, store.AccessQuotaExhausted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset := map[string]any{"enabled": true, "expires_at": nil, "quota": 0, "upload": 0, "download": 0}
			if err := f.app.Store.DB.Model(&store.User{}).Where("id = ?", uid).Updates(reset).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.app.Store.DB.Model(&store.User{}).Where("id = ?", uid).Updates(tc.values).Error; err != nil {
				t.Fatal(err)
			}
			users, err := f.app.Store.EligibleUsers(ctx, nid)
			if err != nil || len(users) != 0 {
				t.Fatal("SQL admission disagrees")
			}
			view := responseMap(t, f.request("GET", "/api/admin/users", nil, nil), 200)["items"].([]any)[0].(map[string]any)
			if view["access_state"] != string(tc.want) {
				t.Fatal("admin admission disagrees")
			}
			view = responseMap(t, f.request("GET", up+"/connections", nil, nil), 200)
			if len(view["items"].([]any)) != 0 || view["access_state"] != string(tc.want) {
				t.Fatal("export admission disagrees")
			}
			responseMap(t, f.request("GET", jsonPath, nil, map[string]string{"If-None-Match": tag}), 403)
		})
	}
	f.app.Store.DB.Model(&store.User{}).Where("id = ?", uid).Updates(map[string]any{"enabled": true, "expires_at": nil, "quota": 0, "upload": 0, "download": 0})
	for _, tc := range []struct {
		name   string
		values map[string]any
	}{
		{"disabled", map[string]any{"enabled": false}},
		{"quota", map[string]any{"traffic_limit": 100, "upload": 50, "download": 50}},
		{"deleted", map[string]any{"deleted_at": time.Now()}},
	} {
		t.Run("node "+tc.name, func(t *testing.T) {
			f.app.Store.DB.Model(&store.Node{}).Where("id = ?", nid).Updates(map[string]any{"enabled": true, "traffic_limit": 0, "upload": 0, "download": 0, "deleted_at": nil})
			if err := f.app.Store.DB.Model(&store.Node{}).Where("id = ?", nid).Updates(tc.values).Error; err != nil {
				t.Fatal(err)
			}
			users, err := f.app.Store.EligibleUsers(ctx, nid)
			if err != nil || len(users) != 0 {
				t.Fatal("inactive node admitted users")
			}
			empty := f.request("GET", jsonPath, nil, map[string]string{"If-None-Match": tag})
			if empty.Code != 200 || empty.Body.String() != "[]" {
				t.Fatal("inactive node exported or stale 304")
			}
		})
	}
	f.app.Store.DB.Model(&store.Node{}).Where("id = ?", nid).Updates(map[string]any{"enabled": true, "traffic_limit": 0, "upload": 0, "download": 0, "deleted_at": nil})
	f.app.Store.DB.Model(&store.NodeUser{}).Where("user_id = ?", uid).Update("enabled", false)
	if w := f.request("GET", jsonPath, nil, nil); w.Body.String() != "[]" {
		t.Fatal("revoked assignment exported")
	}
	f.app.Store.DB.Model(&store.NodeUser{}).Where("user_id = ?", uid).Update("enabled", true)
	// A second user does not inherit the first user's node assignment.
	second := responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "No nodes", "enabled": true}, nil), 200)
	secondPath := fmt.Sprintf("/api/admin/users/%d/subscription", uint64(second["id"].(float64)))
	second = responseMap(t, f.request("POST", secondPath, nil, nil), 200)
	secondURL, _ := url.Parse(second["urls"].(map[string]any)["xray"].(string))
	if w := f.request("GET", secondURL.Path, nil, nil); w.Code != 200 || w.Body.String() != "[]" {
		t.Fatal("cross-user nodes leaked")
	}
	responseMap(t, f.request("POST", up+"/rotate-credentials", nil, nil), 200)
	if w := f.request("GET", jsonPath, nil, map[string]string{"If-None-Match": tag}); w.Code != 200 || bytes.Equal(w.Body.Bytes(), profiles.Body.Bytes()) {
		t.Fatal("credential rotation not reflected")
	}
	responseMap(t, f.request("POST", up+"/subscription/status", map[string]bool{"enabled": false}, nil), 200)
	responseMap(t, f.request("GET", jsonPath, nil, map[string]string{"If-None-Match": tag}), 404)
	responseMap(t, f.request("POST", up+"/subscription/status", map[string]bool{"enabled": true}, nil), 200)
	// Serialize concurrent rotation on the user row; one subscription survives.
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := f.request("POST", up+"/subscription/rotate", nil, nil)
			if w.Code != 200 {
				t.Errorf("rotation status %d", w.Code)
			}
		}()
	}
	wg.Wait()
	responseMap(t, f.request("GET", jsonPath, nil, map[string]string{"If-None-Match": tag}), 404)
	current := responseMap(t, f.request("GET", up+"/subscription", nil, nil), 200)
	currentURL, _ := url.Parse(current["urls"].(map[string]any)["xray"].(string))
	if w := f.request("GET", currentURL.Path, nil, nil); w.Code != 200 {
		t.Fatal("latest token unavailable")
	}
	f.app.Store.DB.Model(&store.UserSubscription{}).Where("user_id = ?", uid).Count(&count)
	if count != 1 {
		t.Fatal("concurrent duplicate subscriptions")
	}
	logs, total, err := f.app.Store.SubscriptionHistory(ctx, uid, 1, 100)
	if err != nil || total == 0 || len(logs) == 0 {
		t.Fatal("subscription history was not persisted", total, err)
	}
	data, err := json.Marshal(logs)
	if err != nil || bytes.Contains(data, []byte(token)) {
		t.Fatal("token leaked into subscription history", err)
	}
	if exists, err := f.app.Redis.Exists(ctx, f.app.key(fmt.Sprintf("subscription-log:%d", uid))).Result(); err != nil || exists != 0 {
		t.Fatal("subscription history was duplicated in Redis", exists, err)
	}
	var audits []store.Audit
	f.app.Store.DB.Find(&audits)
	data, _ = json.Marshal(audits)
	if bytes.Contains(data, []byte(token)) {
		t.Fatal("token in audit")
	}
	responseMap(t, f.request("DELETE", up, nil, nil), 200)
	responseMap(t, f.request("GET", currentURL.Path, nil, map[string]string{"If-None-Match": tag}), 403)
}

func TestSubscriptionFormatsAndLimits(t *testing.T) {
	f := subscriptionApp(t)
	result := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": "XHTTP", "address": "example.com", "protocol": "vmess", "enabled": true, "traffic_rate": 1, "settings": map[string]any{"port": 443, "transport": "xhttp", "security": "tls", "server_name": "example.com", "path": "/x", "xhttp_mode": "stream-up"}}, nil), 200)
	nid := uint64(result["id"].(float64))
	result = responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Test", "enabled": true, "node_ids": []uint64{nid}}, nil), 200)
	uid := uint64(result["id"].(float64))
	path := fmt.Sprintf("/api/admin/users/%d/subscription", uid)
	result = responseMap(t, f.request("POST", path, nil, nil), 200)
	if len(result["unsupported_links"].([]any)) != 1 {
		t.Fatal("unsupported format not described")
	}
	u, _ := url.Parse(result["urls"].(map[string]any)["links"].(string))
	token := strings.Split(u.Path, "/")[2]
	responseMap(t, f.request("GET", u.Path+"?strict=1", nil, nil), 422)
	if w := f.request("GET", "/sub/"+token+"/xray", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "stream-up") {
		t.Fatal("lossless JSON unavailable")
	}
	f.app.Redis.Set(context.Background(), f.app.key("subscription-limit:token:"+secret.Hash(token)), 60, time.Minute)
	if w := f.request("GET", u.Path, nil, nil); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal("token limit missing")
	}
	f.app.Redis.Set(context.Background(), f.app.key("subscription-limit:ip:"+secret.Hash("192.0.2.44")), 120, time.Minute)
	if w := f.request("GET", u.Path, nil, nil); w.Code != 429 {
		t.Fatal("IP limit missing")
	}
	old := f.app.Redis
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	defer dead.Close()
	f.app.Redis = dead
	if w := f.request("GET", u.Path, nil, nil); w.Code != 503 {
		t.Fatal("Redis outage did not fail closed")
	}
	f.app.Redis = old
}
