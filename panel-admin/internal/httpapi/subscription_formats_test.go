package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/protocol"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"gorm.io/gorm"
)

func TestPHPSubscriptionFormatsAndTrafficMetadata(t *testing.T) {
	f := subscriptionApp(t)
	nodeIDs := []uint64{}
	fixtures := []struct {
		kind     string
		settings map[string]any
	}{
		{"ss2022", map[string]any{"port": 443}},
		{"vmess", map[string]any{"port": 443, "transport": "ws", "security": "tls", "server_name": "node.example.com", "path": "/test"}},
		{"vless", map[string]any{"port": 443, "security": "reality", "server_name": "node.example.com", "reality": map[string]any{"target": "node.example.com:443"}}},
		{"trojan", map[string]any{"port": 443, "server_name": "node.example.com"}},
		{"vmess", map[string]any{"port": 443, "transport": "xhttp", "security": "tls", "server_name": "node.example.com", "xhttp_mode": "stream-up"}},
		{"vless", map[string]any{"port": 443, "security": "none", "vless_encryption": true}},
	}
	for i, fixture := range fixtures {
		result := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": fmt.Sprintf("Format Node %d", i), "address": "node.example.com", "protocol": fixture.kind, "enabled": true, "traffic_rate": 1, "settings": fixture.settings}, nil), 200)
		nodeIDs = append(nodeIDs, uint64(result["id"].(float64)))
	}
	result := responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Format user", "enabled": true, "quota": int64(130 * (1 << 30)), "node_ids": nodeIDs}, nil), 200)
	id := uint64(result["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", id)
	if err := f.app.Store.DB.Model(&store.User{}).Where("id = ?", id).Updates(map[string]any{"upload": int64((283*(1<<30) + 50) / 100), "download": int64(40 * (1 << 30))}).Error; err != nil {
		t.Fatal(err)
	}
	result = responseMap(t, f.request("POST", up+"/subscription", nil, nil), 200)
	infos := result["info_names"].([]any)
	if infos[0] != "剩余流量：87.17 GiB" || infos[1] != "已用流量：42.83 GiB" || infos[2] != "套餐到期：长期有效" {
		t.Fatal("traffic labels differ from counters")
	}
	catalog := result["formats"].([]any)
	if len(catalog) < 9 {
		t.Fatal("format catalog incomplete")
	}
	u, _ := url.Parse(result["urls"].(map[string]any)["auto"].(string))
	base := u.Path
	expected := map[string]int{"json": 6, "clash": 3, "mihomo": 5, "singbox": 3, "v2rayjson": 3, "sip008": 1, "sip002": 1, "ss": 1, "v2ray": 1, "trojan": 1, "xray": 6, "base64": 5, "links": 5}
	for format, count := range expected {
		w := f.request("GET", base+"/"+format+"?info=0", nil, nil)
		if w.Code != 200 || w.Header().Get("X-Subscription-Node-Count") != fmt.Sprint(count) {
			t.Fatalf("%s membership/status mismatch: %d %s", format, w.Code, w.Header().Get("X-Subscription-Node-Count"))
		}
		if w.Header().Get("Subscription-Userinfo") != "upload=3038689362; download=42949672960; total=139586437120; expire=0" {
			t.Fatal("metadata header mismatch")
		}
		if format == "json" {
			meta := responseMap(t, w, 200)
			if meta["version"] != float64(4) || meta["remaining_traffic"] != float64(93598074798) || meta["traffic_unlimited"] != false {
				t.Fatal("SSPanel metadata shape")
			}
			urls := meta["sub_url"].(map[string]any)
			if urls["clash"] == nil || urls["sing-box"] == nil {
				t.Fatal("format discovery missing")
			}
		}
	}
	for ua, want := range map[string]string{"Shadowrocket/1": "text/plain", "ClashMetaForAndroid": "application/yaml", "SFA/1.14": "application/json"} {
		w := f.request("GET", base, nil, map[string]string{"User-Agent": ua})
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), want) || w.Header().Get("Vary") != "User-Agent" {
			t.Fatal("client detection failed", ua, w.Code)
		}
	}
	shadow := f.request("GET", base, nil, map[string]string{"User-Agent": "Shadowrocket/1"})
	raw, err := base64.StdEncoding.DecodeString(shadow.Body.String())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 8 || shadow.Header().Get("X-Subscription-Info-Nodes") != "3" {
		t.Fatal("Shadowrocket information entries missing")
	}
	for i, name := range []string{"剩余流量：87.17 GiB", "已用流量：42.83 GiB", "套餐到期：长期有效"} {
		u, err := url.Parse(lines[i])
		if err != nil || u.Fragment != name {
			t.Fatal("information entry label")
		}
	}
	responseMap(t, f.request("GET", base+"/singbox?strict=1", nil, nil), 422)
	for _, item := range catalog {
		format := item.(map[string]any)
		if format["id"] == "singbox" {
			found := false
			for _, excluded := range format["excluded_nodes"].([]any) {
				if strings.Contains(excluded.(map[string]any)["reason"].(string), "REALITY 握手") {
					found = true
				}
			}
			if !found {
				t.Fatal("sing-box handshake incompatibility not explained")
			}
		}
	}
	// Query options cannot bypass capability or authorization checks.
	responseMap(t, f.request("GET", base+"/links?strict=1", nil, nil), 422)
	responseMap(t, f.request("GET", base+"/links?info=bad", nil, nil), 400)
	responseMap(t, f.request("GET", base+"/xray/unexpected", nil, nil), 404)
	w := f.request("GET", base+"/xray?info=0", nil, nil)
	tag := w.Header().Get("ETag")
	f.app.Store.DB.Model(&store.User{}).Where("id = ?", id).Update("download", int64(41000000000))
	changed := f.request("GET", base+"/xray?info=0", nil, map[string]string{"If-None-Match": tag})
	if changed.Code != 200 || changed.Header().Get("ETag") == tag {
		t.Fatal("usage-only changes did not update metadata")
	}
	expires := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	f.app.Store.DB.Model(&store.User{}).Where("id = ?", id).Updates(map[string]any{"quota": 0, "expires_at": expires})
	meta := responseMap(t, f.request("GET", base+"/json", nil, nil), 200)
	if meta["traffic_unlimited"] != true || meta["remaining_traffic"] != nil || meta["expire"] != float64(expires.Unix()) {
		t.Fatal("unlimited/expiry metadata")
	}
}

func TestSubscriptionResetAtomicallyRevokesCredentials(t *testing.T) {
	f := subscriptionApp(t)
	created := responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Reset User", "enabled": true, "quota": 1000}, nil), 200)
	id := uint64(created["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", id)
	responseMap(t, f.request("POST", up+"/subscription", nil, nil), 200)
	read := func() (store.User, store.UserSubscription, protocol.Credentials) {
		t.Helper()
		var user store.User
		var sub store.UserSubscription
		if err := f.app.Store.DB.First(&user, id).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.app.Store.DB.First(&sub, "user_id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		raw, err := f.app.Store.Box.Open(user.CredentialsCipher, "user.credentials.v1")
		if err != nil {
			t.Fatal(err)
		}
		var credentials protocol.Credentials
		if err = json.Unmarshal(raw, &credentials); err != nil {
			t.Fatal(err)
		}
		return user, sub, credentials
	}
	oldUser, oldSub, oldCredentials := read()
	// If the audit cannot commit, neither the token nor credentials may change.
	callback := "test_fail_subscription_audit"
	err := f.app.Store.DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "audits" {
			tx.AddError(errors.New("test audit unavailable"))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	responseMap(t, f.request("POST", up+"/subscription/rotate", nil, nil), 503)
	f.app.Store.DB.Callback().Create().Remove(callback)
	rolledUser, rolledSub, _ := read()
	if !bytes.Equal(rolledUser.CredentialsCipher, oldUser.CredentialsCipher) || rolledSub.TokenHash != oldSub.TokenHash {
		t.Fatal("partial credential reset committed")
	}
	result := responseMap(t, f.request("POST", up+"/subscription/rotate", nil, nil), 200)
	newUser, newSub, newCredentials := read()
	if newCredentials.UUID == oldCredentials.UUID || newCredentials.Password == oldCredentials.Password || newSub.TokenHash == oldSub.TokenHash {
		t.Fatal("token, UUID and password were not all rotated")
	}
	if newUser.Quota != oldUser.Quota || newUser.Upload != oldUser.Upload || newUser.Enabled != oldUser.Enabled {
		t.Fatal("reset changed account entitlement")
	}
	oldToken, err := f.app.Store.SubscriptionToken(oldSub)
	if err != nil {
		t.Fatal(err)
	}
	responseMap(t, f.request("GET", "/sub/"+oldToken+"/xray", nil, nil), 404)
	urls := result["urls"].(map[string]any)
	u, _ := url.Parse(urls["xray"].(string))
	if w := f.request("GET", u.Path, nil, nil); w.Code != 200 {
		t.Fatal("new token unavailable")
	}
	// Disabling/re-enabling the subscription must not rotate credentials again.
	responseMap(t, f.request("POST", up+"/subscription/status", map[string]bool{"enabled": false}, nil), 200)
	responseMap(t, f.request("POST", up+"/subscription/rotate", nil, nil), 200)
	_, disabledSub, rotatedCredentials := read()
	if disabledSub.Enabled || rotatedCredentials.UUID == newCredentials.UUID {
		t.Fatal("rotation re-enabled subscription or retained UUID")
	}
	responseMap(t, f.request("POST", up+"/subscription/status", map[string]bool{"enabled": true}, nil), 200)
	_, enabledSub, enabledCredentials := read()
	if enabledSub.TokenHash != disabledSub.TokenHash || enabledCredentials != rotatedCredentials {
		t.Fatal("status change rotated credentials")
	}
	var audits []store.Audit
	if err := f.app.Store.DB.WithContext(context.Background()).Where("action = ?", "user.subscription_reset").Find(&audits).Error; err != nil {
		t.Fatal(err)
	}
	if len(audits) != 2 {
		t.Fatal("failed transaction left audit or successful reset was not audited")
	}
	names := []string{}
	for _, audit := range audits {
		names = append(names, audit.Resource)
	}
	if !slices.Equal(names, []string{fmt.Sprint(id), fmt.Sprint(id)}) {
		t.Fatal("audit resource mismatch")
	}
}

func TestOldSubscriptionCannotReadConcurrentResetCredentials(t *testing.T) {
	f := subscriptionApp(t)
	node := responseMap(t, f.request("POST", "/api/admin/nodes", map[string]any{"name": "Concurrent reset node", "address": "node.example.com", "protocol": "vmess", "enabled": true, "traffic_rate": 1, "settings": map[string]any{"port": 443}}, nil), 200)
	user := responseMap(t, f.request("POST", "/api/admin/users", map[string]any{"name": "Concurrent reset user", "enabled": true, "node_ids": []uint64{uint64(node["id"].(float64))}}, nil), 200)
	id := uint64(user["id"].(float64))
	up := fmt.Sprintf("/api/admin/users/%d", id)
	oldCredentials := responseMap(t, f.request("GET", up, nil, nil), 200)["credentials"].(map[string]any)
	view := responseMap(t, f.request("POST", up+"/subscription", nil, nil), 200)
	oldURL, _ := url.Parse(view["urls"].(map[string]any)["xray"].(string))
	var once sync.Once
	rotated := false
	var rotationError error
	callback := "test_reset_after_subscription_snapshot"
	err := f.app.Store.DB.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "JOIN users ON users.id = user_subscriptions.user_id") {
			once.Do(func() {
				rotationError = f.app.Store.ChangeSubscription(context.Background(), id, 1, "127.0.0.1", "rotate", false)
				rotated = true
			})
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer f.app.Store.DB.Callback().Query().Remove(callback)
	response := f.request("GET", oldURL.Path, nil, nil)
	if !rotated || rotationError != nil {
		t.Fatal("concurrent reset did not execute", rotationError)
	}
	newCredentials := responseMap(t, f.request("GET", up, nil, nil), 200)["credentials"].(map[string]any)
	if response.Code != 200 || !strings.Contains(response.Body.String(), oldCredentials["uuid"].(string)) || strings.Contains(response.Body.String(), newCredentials["uuid"].(string)) {
		t.Fatal("old token observed new connection credentials")
	}
	responseMap(t, f.request("GET", oldURL.Path, nil, nil), 404)
}
