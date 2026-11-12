package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

func TestMySQLAndRedisLicenseCache(t *testing.T) {
	dsn, redisURL := os.Getenv("RELAY_LICENSE_TEST_MYSQL_DSN"), os.Getenv("RELAY_LICENSE_TEST_REDIS_URL")
	if dsn == "" || redisURL == "" {
		t.Skip("set RELAY_LICENSE_TEST_MYSQL_DSN and RELAY_LICENSE_TEST_REDIS_URL for integration tests")
	}
	prefix := "test-relay-license:" + rand.Text()
	open := func(url string) *licenses {
		t.Helper()
		store, err := openLicenses(dsn, url, prefix)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.close)
		return store
	}
	reader, writer, uncached := open(redisURL), open(redisURL), open("")
	if err := writer.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := writer.migrate(t.Context()); err != nil {
		t.Fatal("repeat migration:", err)
	}
	expiry := time.Now().Add(time.Minute).Truncate(time.Second)
	id, code, err := writer.issue(t.Context(), expiry, testPanelIPs, licenseCustomer{})
	if err != nil {
		t.Fatal(err)
	}
	hash := codeHash(code)
	key := reader.cache.key(hash)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		writer.db.WithContext(ctx).Delete(&licenseRecord{ID: id})
		if cache, err := newLicenseCache(redisURL, prefix); err == nil {
			defer cache.redis.Close()
			cache.redis.Del(ctx, key)
		}
	})
	if err := writer.db.Model(&licenseRecord{ID: id}).Update("panel_ips", "").Error; err != nil {
		t.Fatal(err)
	}
	if _, status, err := reader.lookup(t.Context(), hash, testPanelIPs); err != nil || status != "panel_unbound" {
		t.Fatalf("unbound legacy license got %q, %v", status, err)
	}
	if err := writer.bind(t.Context(), id, testPanelIPs); err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int64
	if err := reader.db.Callback().Query().Before("gorm:query").Register("test:query-count", func(*gorm.DB) { queries.Add(1) }); err != nil {
		t.Fatal(err)
	}

	group, ctx := errgroup.WithContext(t.Context())
	for range 100 {
		group.Go(func() error {
			till, status, err := reader.lookup(ctx, hash, testPanelIPs)
			if err != nil || status != "active" || !till.Equal(expiry) {
				return fmt.Errorf("cold lookup got %v, %s, %v", till, status, err)
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		t.Fatal(err)
	}
	if got := queries.Load(); got != 1 {
		t.Fatalf("100 simultaneous checks read MySQL %d times", got)
	}
	if ttl, err := reader.cache.redis.TTL(t.Context(), key).Result(); err != nil || ttl <= 0 || ttl > cacheTTL {
		t.Fatalf("cache TTL: %v, %v", ttl, err)
	}

	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	handler := newHandler(reader.lookup, private)
	const nonce = "AAAAAAAAAAAAAAAAAAAAAA"
	checkGrant(t, handler, public, code, nonce, "active")
	checkGrant(t, handler, public, code, "AQAAAAAAAAAAAAAAAAAAAA", "active")
	if got := queries.Load(); got != 1 {
		t.Fatalf("warm cache still queried MySQL: %d", got)
	}

	renewed := expiry.Add(time.Hour)
	if err := writer.update(t.Context(), id, renewed, false); err != nil {
		t.Fatal(err)
	}
	if err := reader.cache.redis.Get(t.Context(), key).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("renew did not invalidate the shared cache:", err)
	}
	if till, status, err := reader.lookup(t.Context(), hash, testPanelIPs); err != nil || status != "active" || !till.Equal(renewed) {
		t.Fatalf("reader did not see renewal: %v, %s, %v", till, status, err)
	}

	badWriter := open(redisURL)
	badWriter.cache.redis.Close()
	if err := badWriter.update(t.Context(), id, time.Time{}, true); !errors.Is(err, errCacheInvalidation) {
		t.Fatalf("write during failed invalidation: %v", err)
	}
	if till, status, err := uncached.lookup(t.Context(), hash, testPanelIPs); err != nil || status != "active" || !till.Equal(renewed) {
		t.Fatalf("failed invalidation did not roll back: %v, %s, %v", till, status, err)
	}

	if err := writer.bind(t.Context(), id, testPanelIPs[1:]); err != nil {
		t.Fatal(err)
	}
	if err := reader.cache.redis.Get(t.Context(), key).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("changing panel IPs did not invalidate the shared cache:", err)
	}
	checkGrant(t, handler, public, code, nonce, "panel_ip_mismatch", testPanelIPs[0])
	checkGrant(t, handler, public, code, nonce, "active", testPanelIPs[1])
	const reservation = loadingPrefix + "before-revoke"
	if err := reader.cache.redis.Set(t.Context(), key, reservation, loadingTimeout).Err(); err != nil {
		t.Fatal(err)
	}
	if err := writer.update(t.Context(), id, time.Time{}, true); err != nil {
		t.Fatal(err)
	}
	stale := fmt.Sprintf(`{"expires_at":%d,"revoked":false}`, renewed.Unix())
	if err := publishState.Run(t.Context(), reader.cache.redis, []string{key}, reservation, stale, cacheTTL.Milliseconds()).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("a delayed cache fill restored the revoked license:", err)
	}
	if err := reader.cache.redis.Get(t.Context(), key).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("revoke did not invalidate the shared cache:", err)
	}
	checkGrant(t, handler, public, code, nonce, "revoked")
	if err := writer.update(t.Context(), id, renewed, false); err == nil {
		t.Fatal("renewal restored a revoked license")
	}
	const unknown = "rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	checkGrant(t, handler, public, unknown, nonce, "invalid")
	if err := reader.cache.redis.Get(t.Context(), reader.cache.key(codeHash(unknown))).Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("invalid license was cached:", err)
	}
	reader.cache.redis.Close()
	checkGrant(t, handler, public, code, nonce, "revoked")
}
