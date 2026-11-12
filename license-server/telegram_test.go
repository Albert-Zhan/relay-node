package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

const testTelegramAdmin int64 = 12345678901

func TestReadTelegramConfig(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "config.json")
	write := func(contents string) {
		t.Helper()
		if err := os.WriteFile(filename, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RELAY_LICENSE_TELEGRAM_TOKEN", "")
	write(`{"telegram":{"bot_token":"123:from-file","admin_user_id":12345678901}}`)
	config, err := readTelegramConfig(filename)
	if err != nil || config.AdminID != testTelegramAdmin || config.Token != "123:from-file" {
		t.Fatal("failed to load Telegram configuration")
	}
	t.Setenv("RELAY_LICENSE_TELEGRAM_TOKEN", "123:from-env")
	config, err = readTelegramConfig(filename)
	if err != nil || config.Token != "123:from-env" {
		t.Fatal("environment token did not take precedence")
	}
	for _, invalid := range []string{
		`{"telegram":{"admin_user_id":"12345678901","bot_token":"123:private"}}`,
		`{"telegram":{"admin_user_id":-1}}`,
		`{"telegram":{"admin_user_id":0}}`,
		`{"telegram":{"admin_user_id":123,"unknown":"123:private"}}`,
	} {
		write(invalid)
		if _, err := readTelegramConfig(filename); err == nil || strings.Contains(err.Error(), "123:private") {
			t.Fatal("invalid config was accepted or exposed its token")
		}
	}
}

func TestTelegramBotPollsAndRepliesOnlyToAdminPrivateChat(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var observed []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bot123:fake/getMe":
			io.WriteString(w, `{"ok":true,"result":{"id":123,"is_bot":true,"username":"relay_test_bot"}}`)
		case "/bot123:fake/getUpdates":
			var input struct {
				Offset  int64    `json:"offset"`
				Timeout int      `json:"timeout"`
				Allowed []string `json:"allowed_updates"`
			}
			if err := json.UnmarshalRead(r.Body, &input); err != nil || input.Timeout == 0 || strings.Join(input.Allowed, ",") != "message" {
				t.Error("long polling request missing required fields")
			}
			if input.Offset != 0 {
				if input.Offset != 7 {
					t.Errorf("poll offset was %d, want 7", input.Offset)
				}
				cancel()
				io.WriteString(w, `{"ok":true,"result":[]}`)
				return
			}
			io.WriteString(w, `{"ok":true,"result":[
				{"update_id":1,"message":{"message_id":1,"from":{"id":12},"chat":{"id":12,"type":"private"},"text":"/help"}},
				{"update_id":2,"message":{"message_id":2,"from":{"id":12345678901},"chat":{"id":-1,"type":"group"},"text":"/help"}},
				{"update_id":3,"message":{"message_id":3,"from":{"id":12345678901,"is_bot":true},"chat":{"id":12345678901,"type":"private"},"text":"/help"}},
				{"update_id":4,"message":{"message_id":4,"from":{"id":12345678901},"chat":{"id":12345678901,"type":"private"},"forward_origin":{"type":"hidden_user"},"text":"/help"}},
				{"update_id":5,"message":{"message_id":5,"from":{"id":12345678901},"chat":{"id":12345678901,"type":"private"},"text":"/help@another_bot"}},
				{"update_id":6,"message":{"message_id":6,"from":{"id":12345678901},"chat":{"id":12345678901,"type":"private"},"text":"/help@relay_test_bot"}}
			]}`)
		case "/bot123:fake/sendMessage":
			var input struct {
				ChatID int64  `json:"chat_id"`
				Text   string `json:"text"`
			}
			if err := json.UnmarshalRead(r.Body, &input); err != nil || input.ChatID != testTelegramAdmin {
				t.Error("Telegram reply was sent to the wrong chat")
			}
			observed = append(observed, input.Text)
			io.WriteString(w, `{"ok":true,"result":{}}`)
		default:
			t.Errorf("unexpected Telegram request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	bot := telegramBot{
		api:     &telegramAPI{endpoint: server.URL + "/bot123:fake", client: server.Client()},
		adminID: testTelegramAdmin,
	}
	if err := bot.run(ctx); err != nil {
		t.Fatal(err)
	}
	// Close waits for the last HTTP handler before reading its recorded replies.
	server.Close()
	if len(observed) != 1 || observed[0] != botHelp {
		t.Fatalf("got %d replies, want one reply for the admin", len(observed))
	}
}

func TestTelegramManagementWithMySQLAndRedis(t *testing.T) {
	dsn, redisURL := os.Getenv("RELAY_LICENSE_TEST_MYSQL_DSN"), os.Getenv("RELAY_LICENSE_TEST_REDIS_URL")
	if dsn == "" || redisURL == "" {
		t.Skip("set RELAY_LICENSE_TEST_MYSQL_DSN and RELAY_LICENSE_TEST_REDIS_URL for integration tests")
	}
	store, err := openLicenses(dsn, redisURL, "test-telegram-license")
	if err != nil {
		t.Fatal(err)
	}
	defer store.close()
	ctx := t.Context()
	if err := store.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	bot := telegramBot{store: store, adminID: testTelegramAdmin, user: telegramUser{ID: time.Now().UnixNano(), Username: "relay_test_bot"}}
	const email = "buyer@example.com"
	const remark = "客户备注"
	expiry := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	command := func(messageID int64, text string) string {
		return bot.command(ctx, &telegramMessage{ID: messageID, Text: text})
	}
	issue := "/issue 192.0.2.20,2001:db8::20 " + expiry.Format(time.RFC3339) + " BUYER@EXAMPLE.COM " + remark
	response := command(1, issue)
	var id, code string
	for _, line := range strings.Split(response, "\n") {
		if value, ok := strings.CutPrefix(line, "授权 ID："); ok {
			id = value
		}
		if value, ok := strings.CutPrefix(line, "授权码："); ok {
			code = value
		}
	}
	if !validNonce(id) || !strings.HasPrefix(code, codePrefix) {
		t.Fatal("issuance reply did not contain the license ID and code")
	}
	hash := codeHash(code)
	key := store.cache.key(hash)
	defer func() {
		store.db.Delete(&licenseRecord{ID: id})
		store.cache.redis.Del(context.Background(), key)
	}()
	if replay := command(1, issue); !strings.Contains(replay, id) || strings.Contains(replay, code) {
		t.Fatal("replayed Telegram update issued a second code or exposed the original")
	}
	if got, err := store.licensesByEmail(ctx, email, ""); err != nil || len(got) != 1 || got[0].CodeHash != "" {
		t.Fatal("expected exactly one matching license without its digest")
	}
	for _, target := range []string{id, strings.ToUpper(email)} {
		reply := command(2, "/find "+target)
		if !strings.Contains(reply, id) || !strings.Contains(reply, remark) || !strings.Contains(reply, "2001:db8::20") || strings.Contains(reply, code) {
			t.Fatal("lookup reply is missing metadata or exposed the license code")
		}
	}
	if till, status, err := store.lookup(ctx, hash, testPanelIPs); err != nil || status != "active" || !till.Equal(expiry) {
		t.Fatalf("initial authorization got %v, %q, %v", till, status, err)
	}
	if cached, err := store.cache.redis.Get(ctx, key).Result(); err != nil || strings.Contains(cached, email) || strings.Contains(cached, remark) {
		t.Fatal("authorization cache did not contain only authorization state")
	}

	later := expiry.Add(72 * time.Hour)
	if reply := command(3, "/renew "+id+" "+later.Format(time.RFC3339)); !strings.Contains(reply, later.Format(time.RFC3339)) {
		t.Fatalf("unexpected renewal reply: %s", reply)
	}
	if err := store.cache.redis.Get(ctx, key).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("Telegram renewal did not invalidate the authorization cache")
	}
	if reply := command(4, "/renew "+id+" "+expiry.Format(time.RFC3339)); !strings.Contains(reply, "保留较晚") {
		t.Fatal("renewal shortened the existing license")
	}
	if till, status, err := store.lookup(ctx, hash, testPanelIPs); err != nil || status != "active" || !till.Equal(later) {
		t.Fatalf("renewed authorization got %v, %q, %v", till, status, err)
	}

	if reply := command(5, "/revoke "+id); !strings.Contains(reply, id) {
		t.Fatal("revocation was not confirmed")
	}
	if err := store.cache.redis.Get(ctx, key).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("Telegram revocation did not invalidate the authorization cache")
	}
	if _, status, err := store.lookup(ctx, hash, testPanelIPs); err != nil || status != "revoked" {
		t.Fatalf("revoked authorization got %q, %v", status, err)
	}
	if reply := command(6, fmt.Sprintf("/renew %s %s", id, later.Format(time.RFC3339))); !strings.Contains(reply, "已撤销") {
		t.Fatal("Telegram renewed a revoked license")
	}
}
