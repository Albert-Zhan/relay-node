package httpapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/messaging"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"gorm.io/gorm"
)

type botCall struct {
	Method string
	Input  map[string]any
}
type fakeBot struct {
	Calls   []botCall
	Members map[int64]telegram.Member
	Fail    error
}

func (b *fakeBot) Call(_ context.Context, method string, input, output any) error {
	raw, _ := json.Marshal(input)
	var values map[string]any
	json.Unmarshal(raw, &values)
	b.Calls = append(b.Calls, botCall{method, values})
	if b.Fail != nil {
		return b.Fail
	}
	if output == nil {
		return nil
	}
	var value any
	switch method {
	case "getChatMember":
		value = b.Members[int64(values["user_id"].(float64))]
	case "getChat":
		value = telegram.Chat{ID: -1001, Type: "supergroup", Permissions: map[string]bool{"can_send_messages": true, "can_send_polls": false}}
	case "getMe":
		value = telegram.User{ID: 123456, Username: "panel_test_bot", IsBot: true}
	default:
		value = map[string]any{}
	}
	raw, _ = json.Marshal(value)
	return json.Unmarshal(raw, output)
}
func enableTestBot(f *subscriptionFixture) *fakeBot {
	b := &fakeBot{Members: map[int64]telegram.Member{123456: {Status: "administrator", CanInvite: true, CanDelete: true, CanPin: true, CanRestrict: true}}}
	cfg := config.Telegram{Token: "123456:abcdefghijklmnopqrstuvwx", Username: "panel_test_bot", WebhookSecret: strings.Repeat("s", 40)}
	f.app.Config.Telegram = cfg
	f.app.Messages.Config.Telegram = cfg
	f.app.Messages.Bot = b
	return b
}
func countNotices(t *testing.T, f *subscriptionFixture, kind string) int64 {
	t.Helper()
	var count int64
	if err := f.app.Store.DB.Model(&store.Notification{}).Where("kind=?", kind).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}
func TestNotificationBusinessEventsAndOwnerPreferences(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "notices-alice@example.com")
	bob, _ := commercePerson(t, f, "notices-bob@example.com")
	_, price := commercePlan(t, f, "Notice annual", -1)
	commerceCredit(t, f, a.UserID, 5000, "notice-credit-001")
	commerceCredit(t, f, a.UserID, 5000, "notice-credit-001")
	order := responseMap(t, alice.request("POST", "/api/user/orders", map[string]any{"kind": "product", "price_id": price, "request_id": "notice-order-001"}, nil), 201)
	path := fmt.Sprintf("/api/user/orders/%d/pay", uint64(order["id"].(float64)))
	for range 2 {
		responseMap(t, alice.request("POST", path, nil, nil), 200)
	}
	if countNotices(t, f, "payment") != 2 || countNotices(t, f, "plan") != 1 {
		t.Fatal("duplicate/missing business notification")
	}
	inbox := responseMap(t, alice.request("GET", "/api/user/notifications", nil, nil), 200)
	if inbox["unread"] != float64(3) {
		t.Fatal(inbox)
	}
	id := inbox["items"].([]any)[0].(map[string]any)["id"]
	responseMap(t, bob.request("POST", "/api/user/notifications/read", map[string]any{"id": id}, nil), 200)
	if responseMap(t, alice.request("GET", "/api/user/notifications", nil, nil), 200)["unread"] != float64(3) {
		t.Fatal("cross owner read mutation")
	}
	responseMap(t, alice.request("POST", "/api/user/notifications/read", map[string]any{"id": id}, map[string]string{"X-CSRF-Token": ""}), 403)
	responseMap(t, alice.request("POST", "/api/user/notifications/read", map[string]any{"id": 0}, nil), 200)
	prefs := store.DefaultNotificationPreferences(a.UserID)
	prefs.TelegramEnabled = true
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 400)
	prefs.TelegramEnabled = false
	prefs.LowTrafficPercent = 0
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 409)
	prefs.LowTrafficPercent = 20
	prefs.Payments = false
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 200)
	commerceCredit(t, f, a.UserID, 100, "notice-credit-002")
	if countNotices(t, f, "payment") != 2 {
		t.Fatal("kind opt out ignored")
	}
	if err := f.app.Store.ExpandNotifications(context.Background(), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var count int64
	f.app.Store.DB.Model(&store.NotificationDelivery{}).Count(&count)
	if count != 0 {
		t.Fatal("external channels must require opt in")
	}
	responseMap(t, bob.request("GET", "/api/admin/messaging", nil, nil), 401)
}
func TestTelegramBindingSecurityWebhookAndPrivateBoundary(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "tg-alice@example.com")
	bot := enableTestBot(f)
	now := time.Now().UTC()
	db := f.app.Store.DB
	responseMap(t, alice.request("POST", "/api/user/telegram/bind", map[string]any{"password": "wrong"}, nil), 400)
	request := func() string {
		d := responseMap(t, alice.request("POST", "/api/user/telegram/bind", map[string]any{"password": portalTestPassword}, nil), 200)
		u, _ := url.Parse(d["url"].(string))
		return u.Query().Get("start")
	}
	token := request()
	var stored store.TelegramBindToken
	db.First(&stored, "user_id=?", a.UserID)
	if stored.TokenHash == token || len(token) > 64 {
		t.Fatal("bind secret stored as plaintext")
	}
	update := telegram.Update{ID: 100, Message: &telegram.Message{ID: 1, Chat: telegram.Chat{ID: 7001, Type: "private"}, From: &telegram.User{ID: 7001, Username: "alice_tg"}, Text: "/start " + token}}
	headers := map[string]string{"X-Telegram-Bot-Api-Secret-Token": f.app.Config.Telegram.WebhookSecret}
	responseMap(t, (portalClient{f: f}).request("POST", "/api/telegram/webhook", update, nil), 403)
	for range 2 {
		responseMap(t, (portalClient{f: f}).request("POST", "/api/telegram/webhook", update, headers), 200)
	}
	binding, err := f.app.Store.TelegramBinding(context.Background(), a.UserID)
	if err != nil || binding == nil || binding.TelegramID != 7001 {
		t.Fatal(binding, err)
	}
	var count int64
	db.Model(&store.NotificationDelivery{}).Count(&count)
	if count != 1 {
		t.Fatal("update not deduplicated", count)
	}
	var delivery store.NotificationDelivery
	db.First(&delivery)
	if strings.Contains(string(delivery.PayloadCipher), "绑定成功") {
		t.Fatal("unencrypted delivery payload")
	}
	now = time.Now().UTC()
	if _, err = f.app.Messages.DeliverOne(context.Background(), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(bot.Calls) == 0 || bot.Calls[len(bot.Calls)-1].Method != "sendMessage" {
		t.Fatal(bot.Calls)
	}
	// No private financial response to a public group command, even when the sender is bound.
	g := store.TelegramGroup{ChatID: -1001, Title: "Test", Enabled: true, Quiet: true, Version: 1}
	if err = db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	groupUpdate := telegram.Update{ID: 101, Message: &telegram.Message{Chat: telegram.Chat{ID: -1001, Type: "supergroup"}, From: &telegram.User{ID: 7001}, Text: "/wallet"}}
	if err = f.app.Messages.HandleUpdate(context.Background(), groupUpdate, "hash", now); err != nil {
		t.Fatal(err)
	}
	db.Model(&store.NotificationDelivery{}).Count(&count)
	if count != 1 {
		t.Fatal("group leaked account query")
	}
	if cmd, _ := messaging.Command("/wallet@someone_else", "panel_test_bot"); cmd != "" {
		t.Fatal("handled another bot's command")
	}
	prefs := store.DefaultNotificationPreferences(a.UserID)
	prefs.TelegramEnabled = true
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 200)
	commerceCredit(t, f, a.UserID, 100, "tg-credit-001")
	if err = db.Model(&store.TelegramBinding{}).Where("user_id=?", a.UserID).Update("updated_at", now).Error; err != nil {
		t.Fatal(err)
	}
	if err = f.app.Store.ExpandNotifications(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	responseMap(t, alice.request("POST", "/api/user/telegram/unbind", map[string]any{"password": portalTestPassword}, nil), 200)
	db.Model(&store.NotificationDelivery{}).Where("user_id=? AND status='pending'", a.UserID).Count(&count)
	if count != 0 {
		t.Fatal("pending notifications survived unlink")
	}
	// A revoked web session invalidates the issued deep link.
	stale := request()
	db.Model(&store.PortalLoginSession{}).Where("id=?", sessionHashForTest(alice)).Update("revoked_at", now)
	err = db.Transaction(func(tx *gorm.DB) error { return f.app.Store.ConsumeTelegramBindTx(tx, stale, 7002, "other", now) })
	if err == nil {
		t.Fatal("revoked session bind accepted")
	}
}
func TestTelegramBindingMFATokenExpiryAndUniqueIdentity(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "tg-mfa@example.com")
	bob, b := commercePerson(t, f, "tg-other@example.com")
	enableTestBot(f)
	ctx := context.Background()
	now := time.Now().UTC()
	db := f.app.Store.DB
	key := otp.Secret()
	db.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Updates(map[string]any{"totp_cipher": f.app.Store.Box.Seal([]byte(key), fmt.Sprintf("portal.totp.v1:%d", a.UserID)), "totp_enabled_at": now, "mfa_version": 2})
	responseMap(t, alice.request("POST", "/api/user/telegram/bind", map[string]any{"password": portalTestPassword}, nil), 400)
	code, _ := otp.Code(key, now.Unix()/30, 6)
	d := responseMap(t, alice.request("POST", "/api/user/telegram/bind", map[string]any{"password": portalTestPassword, "code": code}, nil), 200)
	u, _ := url.Parse(d["url"].(string))
	token := u.Query().Get("start")
	if err := db.Transaction(func(tx *gorm.DB) error {
		return f.app.Store.ConsumeTelegramBindTx(tx, token, 8001, "one", now.Add(11*time.Minute))
	}); err == nil {
		t.Fatal("expired token accepted")
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return f.app.Store.ConsumeTelegramBindTx(tx, token, 8001, "one", now) }); err != nil {
		t.Fatal(err)
	}
	other, err := f.app.Store.ChangeTelegram(ctx, b.UserID, b.SessionVersion, sessionHashForTest(bob), portalTestPassword, "", "bind", "test", now)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Transaction(func(tx *gorm.DB) error { return f.app.Store.ConsumeTelegramBindTx(tx, other, 8001, "one", now) }); err == nil {
		t.Fatal("Telegram identity reused")
	}
}
func TestNotificationAlertsEpochRenewalLeaseAndRetry(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "alerts@example.com")
	bot := enableTestBot(f)
	ctx := context.Background()
	db := f.app.Store.DB
	now := time.Now().UTC().Truncate(time.Second)
	end := now.Add(48 * time.Hour)
	db.Model(&store.User{}).Where("id=?", a.UserID).Updates(map[string]any{"enabled": true, "quota": 1000, "upload": 950, "expires_at": end})
	db.Create(&store.TelegramBinding{UserID: a.UserID, TelegramID: 9001, CreatedAt: now, UpdatedAt: now})
	p := store.DefaultNotificationPreferences(a.UserID)
	p.TelegramEnabled = true
	if err := f.app.Store.SaveNotificationPrefs(ctx, a.UserID, a.SessionVersion, p, "test"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.app.Store.ScanNotificationAlerts(ctx, now); err != nil {
			t.Fatal(err)
		}
	}
	if countNotices(t, f, "low_traffic") != 1 || countNotices(t, f, "expiry") != 1 {
		t.Fatal("alert duplicate or missing")
	}
	if err := f.app.Store.ExpandNotifications(ctx, now); err != nil {
		t.Fatal(err)
	}
	// A reset/renewal invalidates both old messages before they reach Telegram.
	db.Model(&store.User{}).Where("id=?", a.UserID).Updates(map[string]any{"upload": 0, "expires_at": now.AddDate(0, 1, 0), "notification_traffic_epoch": gorm.Expr("notification_traffic_epoch+1")})
	for range 2 {
		f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global", fmt.Sprintf("%s:tg:rate:chat:9001", f.app.Config.RedisPrefix))
		if _, err := f.app.Messages.DeliverOne(ctx, time.Now().UTC().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if len(bot.Calls) != 0 {
		t.Fatal("stale alert sent")
	}
	commerceCredit(t, f, a.UserID, 100, "alert-credit-001")
	if err := f.app.Store.ExpandNotifications(ctx, now); err != nil {
		t.Fatal(err)
	}
	f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global", fmt.Sprintf("%s:tg:rate:chat:9001", f.app.Config.RedisPrefix))
	now = time.Now().UTC()
	bot.Fail = &telegram.APIError{Code: 429, RetryAfter: 30}
	if _, err := f.app.Messages.DeliverOne(ctx, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var row store.NotificationDelivery
	if err := db.First(&row, "status='pending'").Error; err != nil {
		t.Fatal(err)
	}
	if row.Attempts != 1 || row.NextAttemptAt.Before(now.Add(30*time.Second)) {
		t.Fatal("429 backoff missing", row)
	}
	bot.Fail = nil
	first, err := f.app.Store.ClaimDelivery(ctx, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.app.Store.ClaimDelivery(ctx, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || first.LeaseToken == second.LeaseToken {
		t.Fatal("lease not recovered")
	}
	if err = f.app.Store.CompleteDelivery(ctx, first, "sent", "", nil); err != nil {
		t.Fatal(err)
	}
	db.First(&row, first.ID)
	if row.Status != "sending" || row.LeaseToken != second.LeaseToken {
		t.Fatal("stale lease overwrote current worker")
	}
	if err = f.app.Store.CompleteDelivery(ctx, second, "pending", "rate_limited", &now); err != nil {
		t.Fatal(err)
	}
	f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global", fmt.Sprintf("%s:tg:rate:chat:9001", f.app.Config.RedisPrefix))
	if _, err = f.app.Messages.DeliverOne(ctx, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	db.First(&row, first.ID)
	if row.Status != "sent" {
		t.Fatal(row.Status)
	}
	db.Model(&store.User{}).Where("id=?", a.UserID).Update("upload", 950)
	if err = f.app.Store.ScanNotificationAlerts(ctx, now); err != nil {
		t.Fatal(err)
	}
	if countNotices(t, f, "low_traffic") != 2 {
		t.Fatal("reset did not start a new alert epoch")
	}
}
func TestTelegramGroupsAdmissionModerationAndConfigurationVersions(t *testing.T) {
	f := subscriptionApp(t)
	bot := enableTestBot(f)
	db := f.app.Store.DB
	ctx := context.Background()
	now := time.Now().UTC()
	g := store.TelegramGroup{ChatID: -1001, Title: "Members", Enabled: true, Quiet: true, ApproveJoinRequests: true, RequireBinding: true, AdminCommands: true, Version: 1}
	if err := db.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	u := telegram.Update{ID: 301, Join: &telegram.JoinRequest{Chat: telegram.Chat{ID: g.ChatID, Type: "supergroup"}, From: telegram.User{ID: 9101}}}
	if err := f.app.Messages.HandleUpdate(ctx, u, "hash", now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Messages.DeliverOne(ctx, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if bot.Calls[len(bot.Calls)-1].Method != "declineChatJoinRequest" {
		t.Fatal(bot.Calls)
	}
	bot.Members[9101] = telegram.Member{Status: "administrator", CanRestrict: true}
	bot.Members[9102] = telegram.Member{Status: "creator"}
	queue := func(key, action string, p messaging.Payload) {
		t.Helper()
		p.Version = g.Version
		if err := db.Transaction(func(tx *gorm.DB) error {
			return f.app.Store.QueueDeliveryTx(tx, store.NotificationDelivery{GroupID: g.ID, Channel: "telegram", Action: action, DedupeKey: key, Priority: 1}, p)
		}); err != nil {
			t.Fatal(err)
		}
		f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global", fmt.Sprintf("%s:tg:rate:chat:%d", f.app.Config.RedisPrefix, g.ChatID))
		if _, err := f.app.Messages.DeliverOne(ctx, time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	before := len(bot.Calls)
	queue("group-admin-safe", "moderate", messaging.Payload{ActorID: 9101, TargetID: 9102, Command: "ban"})
	for _, c := range bot.Calls[before:] {
		if c.Method == "banChatMember" {
			t.Fatal("banned creator")
		}
	}
	bot.Members[9102] = telegram.Member{Status: "member"}
	bot.Members[9101] = telegram.Member{Status: "member"}
	before = len(bot.Calls)
	queue("group-user-safe", "moderate", messaging.Payload{ActorID: 9101, TargetID: 9102, Command: "ban"})
	for _, c := range bot.Calls[before:] {
		if c.Method == "banChatMember" {
			t.Fatal("ordinary member moderator bypass")
		}
	}
	bot.Members[9101] = telegram.Member{Status: "administrator", CanRestrict: true}
	queue("group-unmute", "moderate", messaging.Payload{ActorID: 9101, TargetID: 9102, Command: "unmute"})
	last := bot.Calls[len(bot.Calls)-1]
	if last.Method != "restrictChatMember" || last.Input["permissions"].(map[string]any)["can_send_polls"] != false {
		t.Fatal("unmute ignored group defaults", last)
	}
	db.Model(&store.TelegramGroup{}).Where("id=?", g.ID).Update("version", 2)
	before = len(bot.Calls)
	queue("group-old-rule", "moderate", messaging.Payload{ActorID: 9101, TargetID: 9102, Command: "ban"})
	if len(bot.Calls) != before {
		t.Fatal("old policy job executed")
	}
	// Unconfigured groups are left when the bot is added.
	unknown := telegram.Update{ID: 302, Self: &telegram.MemberUpdate{Chat: telegram.Chat{ID: -9999, Type: "supergroup"}, New: telegram.Member{Status: "member"}}}
	if err := f.app.Messages.HandleUpdate(ctx, unknown, "hash", now); err != nil {
		t.Fatal(err)
	}
	f.app.Redis.Del(ctx, f.app.Config.RedisPrefix+":tg:rate:global")
	if _, err := f.app.Messages.DeliverOne(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if bot.Calls[len(bot.Calls)-1].Method != "leaveChat" {
		t.Fatal("unknown group retained")
	}
}
func TestNotificationBroadcastCursorAndMaintenance(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "broadcast@example.com")
	ctx := context.Background()
	db := f.app.Store.DB
	now := time.Now().UTC()
	if err := f.app.Store.CreateBroadcast(ctx, store.NotificationBroadcast{Title: "Test notice", Body: "<script>plain text</script>", Audience: "users"}, nil, "broadcast-key-001", 1, "test"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.app.Store.ExpandBroadcasts(ctx, now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if countNotices(t, f, "announcement") != 1 {
		t.Fatal("broadcast duplicated")
	}
	var b store.NotificationBroadcast
	db.First(&b)
	if b.Status != "expanded" || b.CursorUserID != a.UserID {
		t.Fatal(b)
	}
	n := store.MaintenanceNotice{Title: strings.Repeat("A", 150), Body: "Maintenance details", StartsAt: now.Add(-time.Minute), Enabled: true, CreatedAt: now, UpdatedAt: now}
	if err := db.Create(&n).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := f.app.Store.ScanMaintenanceNotifications(ctx, now); err != nil {
			t.Fatal(err)
		}
		if err := f.app.Store.ExpandBroadcasts(ctx, now.Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if countNotices(t, f, "maintenance") != 1 {
		t.Fatal("maintenance start duplicate or missing")
	}
	end := now.Add(-time.Second)
	db.Model(&n).Update("ends_at", end)
	if err := f.app.Store.ScanMaintenanceNotifications(ctx, now); err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.ExpandBroadcasts(ctx, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if countNotices(t, f, "maintenance") != 2 {
		t.Fatal("maintenance end missing")
	}
	if err := f.app.Messages.Cleanup(ctx, now.AddDate(0, 0, 91)); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationEmailRevalidationAndAtomicCredit(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "notify-mail@example.com")
	ctx := context.Background()
	db := f.app.Store.DB
	mail := &fakeMail{}
	f.app.Mail = mail
	f.app.Messages.Mail = mail
	prefs := store.DefaultNotificationPreferences(a.UserID)
	prefs.EmailEnabled = true
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 400)
	verified := time.Now().UTC()
	if err := db.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Update("email_verified_at", verified).Error; err != nil {
		t.Fatal(err)
	}
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 200)
	commerceCredit(t, f, a.UserID, 100, "notify-mail-credit")
	if err := f.app.Store.ExpandNotifications(ctx, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.app.Messages.DeliverOne(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if mail.sent != 1 {
		t.Fatal("verified opted-in email not delivered")
	}
	commerceCredit(t, f, a.UserID, 100, "notify-mail-credit2")
	if err := f.app.Store.ExpandNotifications(ctx, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	prefs.EmailEnabled = false
	responseMap(t, alice.request("PUT", "/api/user/notification-preferences", prefs, nil), 200)
	if _, err := f.app.Messages.DeliverOne(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if mail.sent != 1 {
		t.Fatal("pending email survived opt out")
	}
	// Breaking event persistence must roll back the same balance transaction.
	if err := db.Exec("RENAME TABLE notifications TO held_notifications").Error; err != nil {
		t.Fatal(err)
	}
	responseMap(t, f.request("POST", fmt.Sprintf("/api/admin/users/%d/wallet", a.UserID), map[string]any{"amount": 500, "note": "must roll back", "request_id": "atomic-notice-001"}, nil), 503)
	var wallet store.Wallet
	if err := db.First(&wallet, "user_id=?", a.UserID).Error; err != nil {
		t.Fatal(err)
	}
	if wallet.Balance != 200 {
		t.Fatal("credit committed without notification transaction", wallet.Balance)
	}
}
func TestNotificationBroadcastBoundedResume(t *testing.T) {
	f := subscriptionApp(t)
	db := f.app.Store.DB
	ctx := context.Background()
	now := time.Now().UTC()
	users := make([]store.User, 105)
	for i := range users {
		users[i] = store.User{Name: fmt.Sprintf("Audience %d", i), CredentialsCipher: []byte{1}, CreatedAt: now, UpdatedAt: now}
	}
	if err := db.Create(&users).Error; err != nil {
		t.Fatal(err)
	}
	accounts := make([]store.PortalAccount, len(users))
	for i, u := range users {
		accounts[i] = store.PortalAccount{UserID: u.ID, Email: fmt.Sprintf("audience-%d@example.com", i), PasswordHash: "unused-test-hash", SessionVersion: 1, CreatedAt: now, UpdatedAt: now}
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.CreateBroadcast(ctx, store.NotificationBroadcast{Title: "Resumable", Body: "Audience delivery", Audience: "users"}, nil, "resumable-broadcast", 1, "test"); err != nil {
		t.Fatal(err)
	}
	if err := f.app.Store.ExpandBroadcasts(ctx, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if countNotices(t, f, "announcement") != 100 {
		t.Fatal("broadcast batch limit")
	}
	var row store.NotificationBroadcast
	db.First(&row)
	if row.Status != "pending" || row.CursorUserID != users[99].ID {
		t.Fatal("cursor not persisted")
	}
	for range 2 {
		if err := f.app.Store.ExpandBroadcasts(ctx, time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if countNotices(t, f, "announcement") != 105 {
		t.Fatal("cursor resumed incorrectly")
	}
	db.First(&row, row.ID)
	if row.Status != "expanded" || row.DeliveredCount != 105 {
		t.Fatal(row)
	}
}
