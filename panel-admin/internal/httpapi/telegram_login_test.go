package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/otp"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/telegram"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

func tgLoginStart(t *testing.T, f *subscriptionFixture) (portalClient, string, string) {
	t.Helper()
	w := (portalClient{f: f}).request("POST", "/api/user/telegram-login/start", nil, nil)
	d := responseMap(t, w, 201)
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == telegramLoginCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.Path != "/api/user/telegram-login" || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe browser proof cookie")
	}
	u, _ := url.Parse(d["bot_url"].(string))
	id := strings.TrimPrefix(u.Query().Get("start"), "login_")
	if !store.ValidTelegramLoginID(id) || strings.Contains(w.Body.String(), strings.Split(cookie.Value, ".")[1]) {
		t.Fatal("browser secret exposed or invalid deep link")
	}
	return portalClient{f: f, cookie: cookie}, id, d["verification_code"].(string)
}
func tgLoginUpdate(t *testing.T, f *subscriptionFixture, u telegram.Update) {
	t.Helper()
	responseMap(t, (portalClient{f: f}).request("POST", "/api/telegram/webhook", u, map[string]string{"X-Telegram-Bot-Api-Secret-Token": f.app.Config.Telegram.WebhookSecret}), 200)
}
func tgLoginMessage(id, sender int64, text string) telegram.Update {
	return telegram.Update{ID: id, Message: &telegram.Message{ID: id, Date: time.Now().Unix(), From: &telegram.User{ID: sender}, Chat: telegram.Chat{ID: sender, Type: "private"}, Text: text}}
}
func tgLoginCallback(id, sender int64, challenge, answer string) telegram.Update {
	return telegram.Update{ID: id, Callback: &telegram.Callback{ID: fmt.Sprint(id), From: telegram.User{ID: sender}, Data: "tglogin:" + challenge + ":" + answer, Message: &telegram.Message{ID: 1, From: &telegram.User{ID: 123456, IsBot: true}, Chat: telegram.Chat{ID: sender, Type: "private"}}}}
}
func tgLoginBinding(t *testing.T, f *subscriptionFixture, user uint64, enabled bool) {
	t.Helper()
	if err := f.app.Store.DB.Create(&store.TelegramBinding{UserID: user, TelegramID: 7001, LoginEnabled: enabled, LoginVersion: 1, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}).Error; err != nil {
		t.Fatal(err)
	}
}
func tgLoginComplete(t *testing.T, p portalClient, code string, want int) (*httptest.ResponseRecorder, portalClient) {
	t.Helper()
	w := p.request("POST", "/api/user/telegram-login/complete", map[string]any{"confirm": true, "code": code}, nil)
	d := responseMap(t, w, want)
	user := portalClient{f: p.f}
	for _, c := range w.Result().Cookies() {
		if c.Name == portalCookieName {
			user.cookie = c
		}
	}
	if csrf, ok := d["csrf_token"].(string); ok {
		user.csrf = csrf
	}
	return w, user
}
func TestTelegramLoginPrivateConfirmationAndSessionRevocation(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "tglogin@example.com")
	bot := enableTestBot(f)
	tgLoginBinding(t, f, a.UserID, false)
	p, id, _ := tgLoginStart(t, f)
	update := tgLoginMessage(1, 7001, "/start login_"+id)
	responseMap(t, (portalClient{f: f}).request("POST", "/api/telegram/webhook", update, nil), 403)
	tgLoginUpdate(t, f, update)
	if responseMap(t, p.request("GET", "/api/user/telegram-login/status", nil, nil), 200)["status"] != "pending" {
		t.Fatal("login was enabled implicitly")
	}
	responseMap(t, alice.request("POST", "/api/user/telegram/login", map[string]any{"enabled": true, "password": portalTestPassword}, map[string]string{"X-CSRF-Token": ""}), 403)
	responseMap(t, alice.request("POST", "/api/user/telegram/login", map[string]any{"enabled": true, "password": "wrong"}, nil), 400)
	responseMap(t, alice.request("POST", "/api/user/telegram/login", map[string]any{"enabled": true, "password": portalTestPassword}, nil), 200)
	responseMap(t, p.request("POST", "/api/user/telegram-login/cancel", nil, nil), 200)
	p, id, code := tgLoginStart(t, f)
	responseMap(t, (portalClient{f: f}).request("GET", "/api/user/telegram-login/status", nil, nil), 401)
	forged := p
	c := *p.cookie
	c.Value = id + "." + secret.Token()
	forged.cookie = &c
	responseMap(t, forged.request("GET", "/api/user/telegram-login/status", nil, nil), 401)
	tgLoginUpdate(t, f, tgLoginMessage(2, 7001, "/start login_"+id))
	if responseMap(t, p.request("GET", "/api/user/telegram-login/status", nil, nil), 200)["status"] != "confirming" {
		t.Fatal("no private confirmation")
	}
	tgLoginComplete(t, p, "", 401)
	// A real sender in another private chat, a group, and replayed updates cannot approve it.
	tgLoginUpdate(t, f, tgLoginCallback(3, 7002, id, "yes"))
	group := tgLoginCallback(4, 7001, id, "yes")
	group.Callback.Message.Chat = telegram.Chat{ID: -1001, Type: "supergroup"}
	tgLoginUpdate(t, f, group)
	if responseMap(t, p.request("GET", "/api/user/telegram-login/status", nil, nil), 200)["status"] != "confirming" {
		t.Fatal("cross-account or group confirmation")
	}
	var prompt store.NotificationDelivery
	if err := f.app.Store.DB.First(&prompt, "action='telegram_login_prompt'").Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prompt.PayloadCipher), id) {
		t.Fatal("unencrypted outbox")
	}
	for range 4 {
		f.app.Redis.Del(context.Background(), f.app.key("tg:rate:global"), f.app.key("tg:rate:chat:7001"), f.app.key("tg:rate:chat:7002"))
		if _, err := f.app.Messages.DeliverOne(context.Background(), time.Now().UTC().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	found := false
	for _, call := range bot.Calls {
		if call.Method == "sendMessage" && strings.Contains(fmt.Sprint(call.Input["text"]), code) {
			found = true
			if strings.Contains(fmt.Sprint(call.Input), p.cookie.Value) || call.Input["reply_markup"] == nil {
				t.Fatal("unsafe confirmation prompt")
			}
		}
	}
	if !found {
		t.Fatal("confirmation prompt not delivered")
	}
	approved := tgLoginCallback(5, 7001, id, "yes")
	tgLoginUpdate(t, f, approved)
	tgLoginUpdate(t, f, approved)
	d := responseMap(t, p.request("GET", "/api/user/telegram-login/status", nil, nil), 200)
	if d["status"] != "approved" || d["account_hint"] != "***@example.com" {
		t.Fatal(d)
	}
	responseMap(t, p.request("GET", "/api/user/session", nil, nil), 401)
	responseMap(t, p.request("POST", "/api/user/telegram-login/complete", map[string]any{"confirm": false}, nil), 400)
	responseMap(t, p.request("POST", "/api/user/telegram-login/complete", map[string]any{"confirm": true}, map[string]string{"Origin": "https://evil.example"}), 403)
	_, logged := tgLoginComplete(t, p, "", 200)
	if logged.cookie == nil {
		t.Fatal("no website session")
	}
	responseMap(t, logged.request("GET", "/api/user/session", nil, nil), 200)
	responseMap(t, logged.request("GET", "/api/admin/session", nil, nil), 401)
	tgLoginComplete(t, p, "", 401)
	var count int64
	f.app.Store.DB.Model(&store.PortalLoginSession{}).Where("user_id=? AND auth_method='telegram'", a.UserID).Count(&count)
	if count != 1 {
		t.Fatal("challenge created multiple sessions", count)
	}
	responseMap(t, alice.request("POST", "/api/user/telegram/login", map[string]any{"enabled": false, "password": portalTestPassword}, nil), 200)
	responseMap(t, logged.request("GET", "/api/user/session", nil, nil), 401)
	responseMap(t, alice.request("GET", "/api/user/session", nil, nil), 200)
}

func TestTelegramLoginMFAFallbackAndConcurrentSingleUse(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "tg-mfa@example.com")
	enableTestBot(f)
	tgLoginBinding(t, f, a.UserID, true)
	now := time.Now().UTC()
	key := otp.Secret()
	if err := f.app.Store.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Updates(map[string]any{"totp_cipher": f.app.Store.Box.Seal([]byte(key), fmt.Sprintf("portal.totp.v1:%d", a.UserID)), "totp_enabled_at": now, "totp_last_step": -1}).Error; err != nil {
		t.Fatal(err)
	}
	p, id, code := tgLoginStart(t, f)
	tgLoginUpdate(t, f, tgLoginMessage(1, 7001, "/start login_"+id))
	tgLoginUpdate(t, f, tgLoginMessage(2, 7001, "/login "+code))
	w, _ := tgLoginComplete(t, p, "", 200)
	if !strings.Contains(w.Body.String(), `"mfa_required":true`) {
		t.Fatal(w.Body.String())
	}
	tgLoginComplete(t, p, "invalid", 401)
	otpCode, _ := otp.Code(key, now.Unix()/30, 6)
	// All contenders use the same approved request and OTP; locks must admit exactly one.
	_, hash, _ := strings.Cut(p.cookie.Value, ".")
	proof := secret.Hash("telegram-login-browser:" + hash)
	errs := make(chan error, 6)
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := f.app.Store.CompleteTelegramLogin(context.Background(), id, proof, otpCode, store.PortalLoginSession{ID: secret.Token(), CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}, now)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatal("single use lost under concurrency", successes)
	}
	p2, id2, code2 := tgLoginStart(t, f)
	tgLoginUpdate(t, f, tgLoginMessage(3, 7001, "/start login_"+id2))
	tgLoginUpdate(t, f, tgLoginMessage(4, 7001, "/login "+code2))
	tgLoginComplete(t, p2, otpCode, 401)
	fresh, _ := otp.Code(key, now.Unix()/30+1, 6)
	_, logged := tgLoginComplete(t, p2, fresh, 200)
	responseMap(t, logged.request("GET", "/api/user/session", nil, nil), 200)
}

type tgSessionRedisFailure struct{}

func (tgSessionRedisFailure) DialHook(next redis.DialHook) redis.DialHook { return next }
func (tgSessionRedisFailure) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (tgSessionRedisFailure) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		if cmd.Name() == "set" && len(cmd.Args()) > 1 && strings.Contains(fmt.Sprint(cmd.Args()[1]), "user-session:") {
			return errors.New("simulated session persistence failure")
		}
		return next(ctx, cmd)
	}
}
func TestTelegramLoginInvalidationAndRedisFailure(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	alice, a := commercePerson(t, f, "tg-invalid@example.com")
	enableTestBot(f)
	tgLoginBinding(t, f, a.UserID, true)
	next := int64(0)
	approved := func() (portalClient, string) {
		p, id, _ := tgLoginStart(t, f)
		next++
		tgLoginUpdate(t, f, tgLoginMessage(next, 7001, "/start login_"+id))
		next++
		tgLoginUpdate(t, f, tgLoginCallback(next, 7001, id, "yes"))
		return p, id
	}
	p, id := approved()
	f.app.Store.DB.Model(&store.TelegramLoginChallenge{}).Where("id=?", id).Update("expires_at", time.Now().Add(-time.Second))
	tgLoginComplete(t, p, "", 401)
	p, id = approved()
	f.app.Store.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Update("mfa_version", gorm.Expr("mfa_version+1"))
	if responseMap(t, p.request("GET", "/api/user/telegram-login/status", nil, nil), 200)["status"] != "cancelled" {
		t.Fatal("stale MFA proof accepted")
	}
	tgLoginComplete(t, p, "", 401)
	p, id = approved()
	f.app.Store.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Update("disabled", true)
	tgLoginComplete(t, p, "", 401)
	f.app.Store.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Update("disabled", false)
	p, id = approved()
	// A broken Redis after the durable SQL transaction must never issue an auth cookie.
	original := f.app.Redis
	badRedis := redis.NewClient(original.Options())
	badRedis.AddHook(tgSessionRedisFailure{})
	f.app.Redis = badRedis
	w, logged := tgLoginComplete(t, p, "", 503)
	f.app.Redis = original
	if logged.cookie != nil || !strings.Contains(w.Body.String(), "登录服务暂不可用") {
		t.Fatal("authentication failed open")
	}
	var count int64
	f.app.Store.DB.Model(&store.PortalLoginSession{}).Where("user_id=? AND auth_method='telegram' AND revoked_at IS NULL", a.UserID).Count(&count)
	if count != 0 {
		t.Fatal("failed Redis login left an active SQL session")
	}
	badRedis.Close()
	p, id = approved()
	// Unbinding cancels pending proofs and revokes sessions while the password session remains usable.
	responseMap(t, alice.request("POST", "/api/user/telegram/unbind", map[string]any{"password": portalTestPassword}, nil), 200)
	tgLoginComplete(t, p, "", 401)
	responseMap(t, alice.request("GET", "/api/user/session", nil, nil), 200)
}

func TestTelegramLoginPasswordBindingAndRecoveryProofs(t *testing.T) {
	f := subscriptionApp(t)
	portalEnableRegistration(t, f)
	_, a := commercePerson(t, f, "tg-proof@example.com")
	tgLoginBinding(t, f, a.UserID, true)
	s, ctx, now := f.app.Store, context.Background(), time.Now().UTC()
	approved := func() (store.TelegramLoginChallenge, string) {
		t.Helper()
		ch, token, err := s.StartTelegramLogin(ctx, "", "", "192.0.2.1", "Firefox", now)
		if err != nil {
			t.Fatal(err)
		}
		err = s.DB.Transaction(func(tx *gorm.DB) error {
			if _, err := s.PrepareTelegramLoginTx(tx, ch.ID, 7001, now); err != nil {
				return err
			}
			return s.ApproveTelegramLoginTx(tx, ch.ID, 7001, true, now)
		})
		if err != nil {
			t.Fatal(err)
		}
		return ch, secret.Hash("telegram-login-browser:" + token)
	}
	complete := func(ch store.TelegramLoginChallenge, hash, code string) error {
		_, _, err := s.CompleteTelegramLogin(ctx, ch.ID, hash, code, store.PortalLoginSession{ID: secret.Token(), CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}, now)
		return err
	}
	ch, hash := approved()
	if err := s.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Update("session_version", gorm.Expr("session_version+1")).Error; err != nil {
		t.Fatal(err)
	}
	if err := complete(ch, hash, ""); !errors.Is(err, store.ErrPortalPassword) {
		t.Fatal("password revision did not invalidate login", err)
	}
	ch, hash = approved()
	if err := s.DB.Transaction(func(tx *gorm.DB) error { return store.UnbindTelegramTx(tx, a.UserID, "test", now) }); err != nil {
		t.Fatal(err)
	}
	tgLoginBinding(t, f, a.UserID, true)
	if err := complete(ch, hash, ""); err == nil {
		t.Fatal("unbind/rebind revived an old proof")
	}
	key, recovery := otp.Secret(), secret.Token()[:24]
	if err := s.DB.Model(&store.PortalAccount{}).Where("user_id=?", a.UserID).Updates(map[string]any{"totp_cipher": s.Box.Seal([]byte(key), fmt.Sprintf("portal.totp.v1:%d", a.UserID)), "totp_enabled_at": now, "totp_last_step": -1, "mfa_version": gorm.Expr("mfa_version+1")}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.DB.Create(&store.PortalRecoveryCode{UserID: a.UserID, CodeHash: secret.Hash(fmt.Sprintf("recovery:%d:%s", a.UserID, recovery))}).Error; err != nil {
		t.Fatal(err)
	}
	ch, hash = approved()
	if err := complete(ch, hash, recovery); err != nil {
		t.Fatal("recovery login failed", err)
	}
	ch2, hash2 := approved()
	if err := complete(ch2, hash2, recovery); !errors.Is(err, store.ErrFactor) {
		t.Fatal("recovery code was reused", err)
	}
	if err := s.CancelTelegramLogin(ctx, ch2.ID, hash2); err != nil {
		t.Fatal(err)
	}
	if err := complete(ch2, hash2, ""); err == nil {
		t.Fatal("cancelled proof was accepted")
	}
	if err := s.CleanupActivityHistory(ctx, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := s.DB.Model(&store.TelegramLoginChallenge{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("expired proof cleanup", count, err)
	}
}
