package main

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	cacheTTL       = 5 * time.Minute
	cacheTimeout   = 200 * time.Millisecond
	loadingPrefix  = "loading:"
	loadingTimeout = time.Second
)

type licenseCache struct {
	redis  *redis.Client
	prefix string
}

func newLicenseCache(address, prefix string) (*licenseCache, error) {
	if address == "" {
		return nil, nil
	}
	options, err := redis.ParseURL(address)
	if err != nil {
		return nil, errors.New("set RELAY_LICENSE_REDIS_URL to a valid Redis URL")
	}
	if prefix == "" {
		prefix = "relay-license:v1"
	}
	options.DialTimeout = cacheTimeout
	options.ReadTimeout = cacheTimeout
	options.WriteTimeout = cacheTimeout
	options.PoolTimeout = cacheTimeout
	options.MaxRetries = -1
	options.ContextTimeoutEnabled = true
	return &licenseCache{redis: redis.NewClient(options), prefix: prefix}, nil
}

func (c *licenseCache) key(hash string) string { return c.prefix + ":record:v2:" + hash }

func (c *licenseCache) get(ctx context.Context, hash string) (licenseState, error) {
	ctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	value, err := c.redis.Get(ctx, c.key(hash)).Result()
	if errors.Is(err, redis.Nil) || strings.HasPrefix(value, loadingPrefix) {
		return licenseState{}, nil
	}
	if err != nil {
		return licenseState{}, err
	}
	var state licenseState
	if err := json.Unmarshal([]byte(value), &state); err != nil || state.ExpiresAt <= 0 {
		return licenseState{}, errors.New("invalid cached license record")
	}
	return state, nil
}

var publishState = redis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
	return redis.call('PSETEX', KEYS[1], ARGV[3], ARGV[2])
end
return false`)

func (c *licenseCache) fill(ctx context.Context, hash string, state licenseState) {
	data, err := json.Marshal(state)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	key := c.key(hash)
	token := loadingPrefix + rand.Text()
	ok, err := c.redis.SetNX(ctx, key, token, loadingTimeout).Result()
	if err != nil || !ok {
		return
	}
	// Compare the reservation even after a timeout. A delayed Redis write
	// must not restore a license after another process has invalidated it.
	_ = publishState.Run(ctx, c.redis, []string{key}, token, data, cacheTTL.Milliseconds()).Err()
}

func (c *licenseCache) invalidate(ctx context.Context, hash string) error {
	ctx, cancel := context.WithTimeout(ctx, cacheTimeout)
	defer cancel()
	if err := c.redis.Del(ctx, c.key(hash)).Err(); err != nil {
		return errCacheInvalidation
	}
	return nil
}
