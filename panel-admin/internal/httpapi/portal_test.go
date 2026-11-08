package httpapi

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

const portalTestPassword = "portal-test-password"

type portalClient struct {
	f      *subscriptionFixture
	cookie *http.Cookie
	csrf   string
}

func (p portalClient) request(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		if err := json.MarshalWrite(&buf, body); err != nil {
			panic(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "192.0.2.45:1234"
	if p.cookie != nil {
		req.AddCookie(p.cookie)
	}
	req.Header.Set("X-CSRF-Token", p.csrf)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	out := httptest.NewRecorder()
	p.f.app.Router.ServeHTTP(out, req)
	return out
}
func portalSignIn(t *testing.T, f *subscriptionFixture, email, password string) portalClient {
	t.Helper()
	p := portalClient{f: f}
	w := p.request("POST", "/api/user/login", map[string]string{"email": email, "password": password}, nil)
	data := responseMap(t, w, 200)
	if data["role"] != "user" {
		t.Fatal("incorrect role")
	}
	p.cookie = w.Result().Cookies()[0]
	p.csrf = data["csrf_token"].(string)
	if !p.cookie.HttpOnly || p.cookie.Path != "/api/user" || p.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe portal cookie")
	}
	return p
}
func portalRegisterBody(email string) map[string]any {
	return map[string]any{"name": "Portal User", "email": email, "password": portalTestPassword, "password_confirmation": portalTestPassword}
}
func portalEnableRegistration(t *testing.T, f *subscriptionFixture) {
	t.Helper()
	responseMap(t, f.request("PUT", "/api/admin/site", map[string]any{"name": "Example Panel", "tagline": "Portal", "description": "Account and subscription", "announcement": "<script>alert('text')</script>", "support_url": "https://support.example.com", "registration_enabled": true}, nil), 200)
}

func TestPortalRegistrationAndRoleBoundaries(t *testing.T) {
	f := subscriptionApp(t)
	anon := portalClient{f: f}
	site := responseMap(t, anon.request("GET", "/api/public/site", nil, nil), 200)
	if site["registration_enabled"] != false {
		t.Fatal("registration must be opt-in")
	}
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody("first@example.com"), nil), 403)
	portalEnableRegistration(t, f)
	for _, extra := range []string{"role", "quota", "enabled", "node_ids", "user_id"} {
		body := portalRegisterBody("forged@example.com")
		body[extra] = "admin"
		responseMap(t, anon.request("POST", "/api/user/register", body, nil), 400)
	}
	// Registration attempts are rate limited before parsing, including bad fields.
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody("first@example.com"), nil), 429)
	if err := f.app.Redis.Del(context.Background(), f.app.key("portal-limit:register-ip:"+secret.Hash("192.0.2.45"))).Err(); err != nil {
		t.Fatal(err)
	}
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody(" FIRST@Example.COM "), map[string]string{"Origin": "https://evil.example"}), 403)
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody(" FIRST@Example.COM "), nil), 201)
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody("first@example.com"), nil), 409)
	var users []store.User
	f.app.Store.DB.Find(&users)
	if len(users) != 1 || users[0].Enabled {
		t.Fatal("registration created orphan or enabled service")
	}
	user := users[0]
	var account store.PortalAccount
	if err := f.app.Store.DB.First(&account, "user_id = ?", user.ID).Error; err != nil {
		t.Fatal(err)
	}
	if account.Email != "first@example.com" || account.PasswordHash == portalTestPassword || bcrypt.CompareHashAndPassword([]byte(account.PasswordHash), []byte(portalTestPassword)) != nil {
		t.Fatal("password hashing/email normalization")
	}
	raw, err := f.app.Store.Box.Open(user.CredentialsCipher, "user.credentials.v1")
	if err != nil {
		t.Fatal(err)
	}
	var credentials protocol.Credentials
	if err = json.Unmarshal(raw, &credentials); err != nil || credentials.UUID == "" || credentials.Password == portalTestPassword {
		t.Fatal("network credentials coupled to website password")
	}
	p := portalSignIn(t, f, "first@example.com", portalTestPassword)
	profile := responseMap(t, p.request("GET", "/api/user/profile?user_id=999", nil, nil), 200)
	if profile["eligible_nodes"] != float64(0) || profile["user"].(map[string]any)["id"] != float64(user.ID) || profile["user"].(map[string]any)["access_state"] != "disabled" {
		t.Fatal("pending access or scope")
	}
	for _, private := range []string{"password_hash", "session_version", "credentials_cipher", "api_key", "private_key"} {
		if strings.Contains(fmt.Sprint(profile), private) {
			t.Fatal("profile leaks secret", private)
		}
	}
	responseMap(t, p.request("POST", "/api/user/subscription", nil, map[string]string{"X-CSRF-Token": ""}), 403)
	responseMap(t, p.request("POST", "/api/user/subscription", nil, map[string]string{"Origin": "https://evil.example"}), 403)
	responseMap(t, p.request("GET", "/api/admin/session", nil, nil), 401)
	fakeAdmin := p
	copyCookie := *p.cookie
	copyCookie.Name = cookieName
	fakeAdmin.cookie = &copyCookie
	responseMap(t, fakeAdmin.request("GET", "/api/admin/session", nil, nil), 401)
	fakeUser := p
	adminCookie := *f.cookie
	adminCookie.Name = portalCookieName
	fakeUser.cookie = &adminCookie
	responseMap(t, fakeUser.request("GET", "/api/user/session", nil, nil), 401)
	responseMap(t, p.request("PUT", "/api/user/profile", map[string]any{"enabled": true}, nil), 400)
	responseMap(t, p.request("GET", "/api/user/users/999/subscription", nil, nil), 404)
	list := responseMap(t, f.request("GET", "/api/admin/users?q=first%40example.com", nil, nil), 200)
	if list["total"] != float64(1) || list["items"].([]any)[0].(map[string]any)["portal_email"] != account.Email {
		t.Fatal("admin cannot find registered account")
	}
	// Public site has no write route; JavaScript support links are forbidden.
	responseMap(t, anon.request("PUT", "/api/public/site", map[string]any{"name": "evil"}, nil), 404)
	responseMap(t, f.request("PUT", "/api/admin/site", map[string]any{"name": "Unsafe", "support_url": "javascript:alert(1)"}, nil), 400)
	responseMap(t, p.request("POST", "/api/user/logout", nil, nil), 200)
	responseMap(t, p.request("GET", "/api/user/session", nil, nil), 401)
	responseMap(t, f.request("GET", "/api/admin/session", nil, nil), 200)
}

func TestPortalOwnResourcesAndCredentialRevocation(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	anon := portalClient{f: f}
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody("alice@example.com"), nil), 201)
	responseMap(t, anon.request("POST", "/api/user/register", portalRegisterBody("bob@example.com"), nil), 201)
	alice := portalSignIn(t, f, "alice@example.com", portalTestPassword)
	bob := portalSignIn(t, f, "bob@example.com", portalTestPassword)
	var a, b store.PortalAccount
	f.app.Store.DB.First(&a, "email = ?", "alice@example.com")
	f.app.Store.DB.First(&b, "email = ?", "bob@example.com")
	node := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": "Alice Only", "address": "node.example.com", "protocol": "vless", "enabled": true, "traffic_rate": 1, "settings": map[string]any{"port": 443, "transport": "tcp", "security": "reality", "server_name": "example.com", "flow": "xtls-rprx-vision", "reality": map[string]any{"target": "example.com:443"}}}, nil), 200)
	nid := uint64(node["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", a.UserID)
	responseMap(t, f.request("PUT", up, map[string]any{"name": "Alice", "enabled": true, "quota": 1024, "node_ids": []uint64{nid}}, nil), 200)
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/users/%d/status", b.UserID), map[string]bool{"enabled": true}, nil), 200)
	rows := responseMap(t, alice.request("GET", "/api/user/nodes", nil, nil), 200)["items"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["name"] != "Alice Only" {
		t.Fatal("own eligible nodes missing")
	}
	if len(responseMap(t, bob.request("GET", fmt.Sprintf("/api/user/nodes?user_id=%d", a.UserID), nil, nil), 200)["items"].([]any)) != 0 {
		t.Fatal("cross-user nodes leaked")
	}
	if len(responseMap(t, alice.request("GET", "/api/user/connections", nil, nil), 200)["items"].([]any)) != 1 {
		t.Fatal("own connections unavailable")
	}
	day := time.Now().UTC().Format("2006-01-02")
	for _, usage := range []store.DailyUsage{{Day: day, NodeID: nid, UserID: a.UserID, Upload: 11, Download: 22}, {Day: day, NodeID: nid, UserID: b.UserID, Upload: 9999, Download: 9999}} {
		if err := f.app.Store.DB.Create(&usage).Error; err != nil {
			t.Fatal(err)
		}
	}
	daily := responseMap(t, alice.request("GET", fmt.Sprintf("/api/user/profile?user_id=%d", b.UserID), nil, nil), 200)["daily"].([]any)
	if len(daily) != 1 || daily[0].(map[string]any)["upload"] != float64(11) {
		t.Fatal("cross-user usage leaked")
	}
	info := responseMap(t, alice.request("POST", "/api/user/subscription", nil, nil), 200)
	oldURL, _ := url.Parse(info["urls"].(map[string]any)["links"].(string))
	before := f.request("GET", oldURL.Path+"?info=0", nil, nil)
	if before.Code != 200 {
		t.Fatal(before.Body.String())
	}
	rotated := responseMap(t, alice.request("POST", "/api/user/subscription/rotate", nil, nil), 200)
	newURL, _ := url.Parse(rotated["urls"].(map[string]any)["links"].(string))
	responseMap(t, f.request("GET", oldURL.Path, nil, nil), 404)
	after := f.request("GET", newURL.Path+"?info=0", nil, nil)
	if after.Code != 200 || bytes.Equal(before.Body.Bytes(), after.Body.Bytes()) {
		t.Fatal("portal reset did not revoke network credentials")
	}
	if responseMap(t, bob.request("GET", "/api/user/subscription", nil, nil), 200)["initialized"] != false {
		t.Fatal("cross-user subscription mutated")
	}
	var adminAudits int64
	f.app.Store.DB.Model(&store.Audit{}).Where("action = ?", "user.subscription_reset").Count(&adminAudits)
	if adminAudits != 0 {
		t.Fatal("user action misattributed to admin")
	}
	own := responseMap(t, alice.request("GET", "/api/user/activity", nil, nil), 200)["items"].([]any)
	for _, row := range own {
		if row.(map[string]any)["user_id"] != float64(a.UserID) {
			t.Fatal("activity scope")
		}
	}
	for _, state := range []map[string]any{{"quota": 10, "upload": 10}, {"quota": 1024, "upload": 0, "expires_at": time.Now().Add(-time.Hour)}} {
		if err := f.app.Store.DB.Model(&store.User{}).Where("id = ?", a.UserID).Updates(state).Error; err != nil {
			t.Fatal(err)
		}
		responseMap(t, alice.request("GET", "/api/user/profile", nil, nil), 200)
		if len(responseMap(t, alice.request("GET", "/api/user/nodes", nil, nil), 200)["items"].([]any)) != 0 {
			t.Fatal("expired or exhausted service exported nodes")
		}
		_ = portalSignIn(t, f, "alice@example.com", portalTestPassword)
	}
	// Two sessions are both revoked by a website password change; network credentials stay unchanged.
	second := portalSignIn(t, f, "alice@example.com", portalTestPassword)
	responseMap(t, alice.request("POST", "/api/user/password", map[string]string{"current": "incorrect", "password": "next-portal-password", "password_confirmation": "next-portal-password"}, nil), 400)
	responseMap(t, alice.request("POST", "/api/user/password", map[string]string{"current": portalTestPassword, "password": "next-portal-password", "password_confirmation": "mismatch-password"}, nil), 400)
	var userBefore, userAfter store.User
	f.app.Store.DB.First(&userBefore, a.UserID)
	responseMap(t, alice.request("POST", "/api/user/password", map[string]string{"current": portalTestPassword, "password": "next-portal-password", "password_confirmation": "next-portal-password"}, nil), 200)
	responseMap(t, alice.request("GET", "/api/user/session", nil, nil), 401)
	responseMap(t, second.request("GET", "/api/user/session", nil, nil), 401)
	responseMap(t, anon.request("POST", "/api/user/login", map[string]string{"email": a.Email, "password": portalTestPassword}, nil), 401)
	next := portalSignIn(t, f, a.Email, "next-portal-password")
	f.app.Store.DB.First(&userAfter, a.UserID)
	if !bytes.Equal(userBefore.CredentialsCipher, userAfter.CredentialsCipher) {
		t.Fatal("website password changed network credential")
	}
	if err := f.app.Store.ChangeOwnSubscription(context.Background(), a.UserID, a.SessionVersion, "192.0.2.1", "rotate", true); err != store.ErrPortalPassword {
		t.Fatal("stale version accepted", err)
	}
	responseMap(t, f.request("PUT", up+"/account", map[string]any{"email": a.Email, "password": "admin-reset-password", "disabled": false}, nil), 200)
	responseMap(t, next.request("GET", "/api/user/session", nil, nil), 401)
	next = portalSignIn(t, f, a.Email, "admin-reset-password")
	responseMap(t, f.request("PUT", up+"/account", map[string]any{"email": a.Email, "disabled": true}, nil), 200)
	responseMap(t, next.request("GET", "/api/user/profile", nil, nil), 401)
	f.app.Store.DB.First(&userAfter, a.UserID)
	if !userAfter.Enabled {
		t.Fatal("portal disable stopped network service")
	}
	responseMap(t, f.request("GET", "/api/admin/session", nil, nil), 200)
}

func TestPortalProvisioningAndOutage(t *testing.T) {
	f := subscriptionApp(t)
	result := responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Legacy User", "enabled": true}, nil), 200)
	id := uint64(result["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", id)
	if responseMap(t, f.request("GET", up+"/account", nil, nil), 200)["initialized"] != false {
		t.Fatal("legacy user implicitly has login")
	}
	responseMap(t, f.request("PUT", up+"/account", map[string]any{"email": "legacy@example.com"}, nil), 400)
	result = responseMap(t, f.request("PUT", up+"/account", map[string]any{"email": "legacy@example.com", "password": portalTestPassword}, nil), 200)
	if strings.Contains(fmt.Sprint(result), "password_hash") || strings.Contains(fmt.Sprint(result), "session_version") {
		t.Fatal("account endpoint leaked hash/version")
	}
	p := portalSignIn(t, f, "legacy@example.com", portalTestPassword)
	old := f.app.Redis
	dead := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 50 * time.Millisecond})
	defer dead.Close()
	f.app.Redis = dead
	responseMap(t, p.request("GET", "/api/user/profile", nil, nil), 503)
	responseMap(t, (portalClient{f: f}).request("POST", "/api/user/register", portalRegisterBody("outage@example.com"), nil), 503)
	f.app.Redis = old
	responseMap(t, f.request("DELETE", up, nil, nil), 200)
	responseMap(t, p.request("GET", "/api/user/session", nil, nil), 401)
}
