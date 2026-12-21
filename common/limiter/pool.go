package limiter

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

// Leases, namespaces, failure policies and renewal workers remain inbound-local.
type redisEndpoint struct {
	network, addr, username, password string
	db, timeout                       int
}
type sharedRedis struct {
	client *redis.Client
	refs   int
}

func (l *Limiter) borrowRedis(c GlobalDeviceLimitConfig) (*redis.Client, func() error) {
	key := redisEndpoint{c.RedisNetwork, c.RedisAddr, c.RedisUsername, c.RedisPassword, c.RedisDB, c.Timeout}
	l.poolMu.Lock()
	defer l.poolMu.Unlock()
	if l.pools == nil {
		l.pools = make(map[redisEndpoint]*sharedRedis)
	}
	pool := l.pools[key]
	if pool == nil {
		timeout := time.Duration(c.Timeout) * time.Second
		pool = &sharedRedis{client: redis.NewClient(&redis.Options{Network: c.RedisNetwork, Addr: c.RedisAddr, Username: c.RedisUsername, Password: c.RedisPassword, DB: c.RedisDB, DialTimeout: timeout, ReadTimeout: timeout, WriteTimeout: timeout, ContextTimeoutEnabled: true})}
		l.pools[key] = pool
	}
	pool.refs++
	return pool.client, func() error {
		l.poolMu.Lock()
		pool.refs--
		last := pool.refs == 0
		if last {
			delete(l.pools, key)
		}
		l.poolMu.Unlock()
		if last {
			return pool.client.Close()
		}
		return nil
	}
}

// One shared bucket covers both directions, including links opened before a change.
func (l *Limiter) SetMachineMbps(mbps int) { setBucket(l.machine, uint64(mbps)*125000) }

func (l *Limiter) RedisStatus(ctx context.Context) string {
	l.poolMu.Lock()
	clients := make([]*redis.Client, 0, len(l.pools))
	for _, p := range l.pools {
		clients = append(clients, p.client)
	}
	l.poolMu.Unlock()
	if len(clients) == 0 {
		return "off"
	}
	for _, client := range clients {
		if client.Ping(ctx).Err() != nil {
			return "error"
		}
	}
	return "ok"
}
