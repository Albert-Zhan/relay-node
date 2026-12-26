// Package limiter applies node and user bandwidth limits and tracks active IPs.
package limiter

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	log "github.com/sirupsen/logrus"
	"golang.org/x/time/rate"

	"github.com/Albert-Zhan/relay-node/api"
)

type UserInfo struct {
	UID         int
	DeviceLimit int
}

type device struct {
	uid           int
	active        int
	pending       int // Local reservations awaiting global admission.
	lastSeen      time.Time
	deniedSince   time.Time
	revoked       bool
	verifiedUntil time.Time
	epoch         uint64
	checking      chan struct{}
	reservations  map[*reservation]bool
}

type reservation struct{ cancel func() }

type InboundInfo struct {
	mu          sync.Mutex
	users       map[string]UserInfo
	buckets     map[string]*rate.Limiter
	nodeBucket  *rate.Limiter
	devices     map[string]map[string]*device
	occupied    map[string]int // distinct IPs with at least one active or pending reservation
	global      *GlobalDeviceLimitConfig
	redis       *redis.Client
	releasePool func() error
	cancel      context.CancelFunc
	done        chan struct{}
	closed      bool
}

type Limiter struct {
	InboundInfo *sync.Map
	poolMu      sync.Mutex
	pools       map[redisEndpoint]*sharedRedis
	machine     *rate.Limiter
}

func New() *Limiter { return &Limiter{InboundInfo: new(sync.Map), machine: newBucket(0)} }

func newBucket(limit uint64) *rate.Limiter {
	if limit == 0 {
		return rate.NewLimiter(rate.Inf, 1<<20)
	}
	return rate.NewLimiter(rate.Limit(limit), int(min(limit, 1<<20)))
}

func setBucket(bucket *rate.Limiter, limit uint64) {
	if limit == 0 {
		bucket.SetLimit(rate.Inf)
		bucket.SetBurst(1 << 20)
	} else {
		bucket.SetLimit(rate.Limit(limit))
		bucket.SetBurst(int(min(limit, 1<<20)))
	}
}

func userKey(tag string, u api.UserInfo) string {
	return api.UserTag(tag, u)
}

func (l *Limiter) HasInbound(tag string) bool {
	_, ok := l.InboundInfo.Load(tag)
	return ok
}

func (l *Limiter) HasActiveUser(tag, email string) bool {
	if value, ok := l.InboundInfo.Load(tag); ok {
		info := value.(*InboundInfo)
		info.mu.Lock()
		defer info.mu.Unlock()
		for _, device := range info.devices[email] {
			if device.active > 0 {
				return true
			}
		}
	}
	return false
}

func (l *Limiter) AddInboundLimiter(tag string, nodeLimit uint64, users *[]api.UserInfo, global *GlobalDeviceLimitConfig) error {
	if users == nil {
		return errors.New("user list is nil")
	}
	info := &InboundInfo{
		users:      make(map[string]UserInfo, len(*users)),
		buckets:    make(map[string]*rate.Limiter, len(*users)),
		nodeBucket: newBucket(nodeLimit),
		devices:    make(map[string]map[string]*device),
		occupied:   make(map[string]int),
	}
	for _, u := range *users {
		key := userKey(tag, u)
		info.users[key] = UserInfo{UID: u.UID, DeviceLimit: u.DeviceLimit}
		info.buckets[key] = newBucket(u.SpeedLimit)
	}
	if global != nil && global.Enable {
		if err := global.Validate(); err != nil {
			return err
		}
		cfg := *global
		if cfg.LeaseLossPolicy == "" {
			cfg.LeaseLossPolicy = "allow"
		}
		info.global = &cfg
		info.redis, info.releasePool = l.borrowRedis(cfg)
		ctx, cancel := context.WithCancel(context.Background())
		info.cancel, info.done = cancel, make(chan struct{})
		go info.refreshLeases(ctx)
	}
	if old, loaded := l.InboundInfo.Swap(tag, info); loaded {
		return old.(*InboundInfo).close()
	}
	return nil
}

// UpdateNodeLimit preserves the bucket shared by all active links.
func (l *Limiter) UpdateNodeLimit(tag string, limit uint64) error {
	value, ok := l.InboundInfo.Load(tag)
	if !ok {
		return errors.New("node limiter unavailable")
	}
	info := value.(*InboundInfo)
	info.mu.Lock()
	defer info.mu.Unlock()
	if info.closed {
		return errors.New("node limiter closed")
	}
	setBucket(info.nodeBucket, limit)
	return nil
}

func (l *Limiter) UpdateInboundLimiter(tag string, users *[]api.UserInfo) error {
	value, ok := l.InboundInfo.Load(tag)
	if !ok {
		return fmt.Errorf("no such inbound in limiter: %s", tag)
	}
	info := value.(*InboundInfo)
	info.mu.Lock()
	defer info.mu.Unlock()
	for _, u := range *users {
		key := userKey(tag, u)
		if old, ok := info.users[key]; !ok || old.DeviceLimit != u.DeviceLimit {
			info.invalidateLeases(key)
		}
		info.users[key] = UserInfo{UID: u.UID, DeviceLimit: u.DeviceLimit}
		if bucket, ok := info.buckets[key]; ok {
			setBucket(bucket, u.SpeedLimit)
		} else {
			info.buckets[key] = newBucket(u.SpeedLimit)
		}
	}
	return nil
}

func (l *Limiter) RemoveUsers(tag string, keys []string) {
	if value, ok := l.InboundInfo.Load(tag); ok {
		info := value.(*InboundInfo)
		info.mu.Lock()
		defer info.mu.Unlock()
		for _, key := range keys {
			info.invalidateLeases(key)
			delete(info.users, key)
			info.pruneBucket(key)
		}
	}
}

// Caller holds mu. A late Redis reply must not restore an obsolete grant.
func (info *InboundInfo) invalidateLeases(key string) {
	for _, d := range info.devices[key] {
		d.epoch++
		d.verifiedUntil = time.Time{}
		d.deniedSince, d.revoked = time.Time{}, false
	}
}

// pruneBucket runs with mu held. Recent online history is independent of the
// bucket, but in-flight admissions and live connections must keep sharing it.
func (info *InboundInfo) pruneBucket(email string) {
	if _, exists := info.users[email]; exists {
		return
	}
	if info.occupied[email] != 0 {
		return
	}
	delete(info.buckets, email)
}

func (l *Limiter) DeleteInboundLimiter(tag string) error {
	if value, ok := l.InboundInfo.LoadAndDelete(tag); ok {
		return value.(*InboundInfo).close()
	}
	return nil
}

func (l *Limiter) Close() error {
	var errs []error
	l.InboundInfo.Range(func(key, _ any) bool {
		errs = append(errs, l.DeleteInboundLimiter(key.(string)))
		return true
	})
	return errors.Join(errs...)
}

func (info *InboundInfo) close() error {
	info.mu.Lock()
	if info.closed {
		info.mu.Unlock()
		return nil
	}
	info.closed = true
	info.mu.Unlock()
	if info.cancel != nil {
		info.cancel()
		<-info.done
	}
	if info.releasePool != nil {
		return info.releasePool()
	}
	return nil
}

// Acquire reserves an IP until release is called. Reporting never resets this
// reservation, so a long-lived connection continues to count toward the limit.
func (l *Limiter) Acquire(ctx context.Context, tag, email, ip string) ([]*rate.Limiter, func(), error) {
	return l.AcquireWithCancel(ctx, tag, email, ip, nil)
}

// AcquireWithCancel additionally lets a verified Redis renewal denial terminate
// a live policy link. cancel is called outside the limiter lock and must not wait
// for the connection to finish. Redis transport errors do not revoke sessions.
func (l *Limiter) AcquireWithCancel(ctx context.Context, tag, email, ip string, cancel func()) ([]*rate.Limiter, func(), error) {
	// Use one canonical key locally and in Redis. Preserve the complete
	// IPv6 client address; never collapse unrelated hosts into a /64.
	if addr, err := netip.ParseAddr(strings.Trim(ip, "[]")); err == nil {
		ip = addr.Unmap().String()
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	value, ok := l.InboundInfo.Load(tag)
	if !ok {
		return nil, nil, fmt.Errorf("unknown inbound: %s", tag)
	}
	info := value.(*InboundInfo)
	info.mu.Lock()
	user, ok := info.users[email]
	if !ok || info.closed {
		info.mu.Unlock()
		return nil, nil, errors.New("user is no longer available")
	}
	ips := info.devices[email]
	if ips == nil {
		ips = make(map[string]*device)
		info.devices[email] = ips
	}
	d := ips[ip]
	if d == nil || d.active+d.pending == 0 {
		// The two-minute reporting history is not part of admission.
		if user.DeviceLimit > 0 && info.occupied[email] >= user.DeviceLimit {
			info.mu.Unlock()
			return nil, nil, errors.New("local device limit reached")
		}
		info.occupied[email]++
		if d == nil {
			d = &device{uid: user.UID}
			ips[ip] = d
		}
	}
	d.pending++
	epoch := d.epoch
	buckets := []*rate.Limiter{info.nodeBucket, info.buckets[email], l.machine}
	info.mu.Unlock()
	admitted := false
	defer func() {
		if !admitted {
			info.mu.Lock()
			defer info.mu.Unlock()
			d.pending--
			info.releaseIP(email, d)
			if d.pending == 0 && d.active == 0 && d.lastSeen.IsZero() {
				delete(ips, ip)
				if len(ips) == 0 {
					delete(info.devices, email)
				}
			}
			info.pruneBucket(email)
		}
	}()
	info.mu.Lock()
	for {
		if err := ctx.Err(); err != nil {
			info.mu.Unlock()
			return nil, nil, err
		}
		if current, exists := info.users[email]; !exists || current != user || info.closed || d.epoch != epoch {
			info.mu.Unlock()
			return nil, nil, errors.New("device policy changed during admission")
		}
		if info.global == nil || user.DeviceLimit == 0 || time.Now().Before(d.verifiedUntil) {
			break
		}
		if wait := d.checking; wait != nil {
			info.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-wait:
			}
			info.mu.Lock()
			continue
		}
		// Only one caller checks a given credential and IP. Other devices never
		// wait for its Redis round trip. Start the local TTL before the request.
		d.checking = make(chan struct{})
		started := time.Now()
		info.mu.Unlock()
		allowed, err := info.lease(ctx, email, ip, user.DeviceLimit)
		info.mu.Lock()
		close(d.checking)
		d.checking = nil
		if ctx.Err() != nil || info.closed || d.epoch != epoch {
			continue
		}
		if err != nil {
			info.mu.Unlock()
			if info.global.FailClosed {
				return nil, nil, fmt.Errorf("global device limit unavailable: %w", err)
			}
			log.WithError(err).Warn("Global device limit unavailable; allowing connection")
			info.mu.Lock()
			if ctx.Err() != nil || info.closed || d.epoch != epoch {
				continue
			}
			break // Fail-open is never evidence for a reusable lease.
		}
		if !allowed {
			d.verifiedUntil = time.Time{}
			info.mu.Unlock()
			return nil, nil, errors.New("global device limit reached")
		}
		d.deniedSince, d.revoked = time.Time{}, false
		d.verifiedUntil = info.leaseDeadline(started)
		break
	}
	d.pending--
	d.active++
	d.lastSeen = time.Now()
	r := &reservation{cancel: cancel}
	if cancel != nil {
		if d.reservations == nil {
			d.reservations = make(map[*reservation]bool)
		}
		d.reservations[r] = true
	}
	admitted = true
	info.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			info.mu.Lock()
			defer info.mu.Unlock()
			d.active--
			info.releaseIP(email, d)
			delete(d.reservations, r)
			d.lastSeen = time.Now()
			info.pruneBucket(email)
		})
	}
	return buckets, release, nil
}

// Caller holds mu. A pending admission becoming active keeps its slot.
func (info *InboundInfo) releaseIP(email string, d *device) {
	if d.active+d.pending != 0 {
		return
	}
	info.occupied[email]--
	if info.occupied[email] == 0 {
		delete(info.occupied, email)
	}
}

// GetOnlineDevice snapshots active IPs and IPs seen in the last two minutes.
// Active reservations are retained until their connections finish.
func (l *Limiter) GetOnlineDevice(tag string) (*[]api.OnlineUser, error) {
	value, ok := l.InboundInfo.Load(tag)
	if !ok {
		return nil, fmt.Errorf("unknown inbound: %s", tag)
	}
	info := value.(*InboundInfo)
	info.mu.Lock()
	users := make([]api.OnlineUser, 0, len(info.devices))
	cutoff := time.Now().Add(-2 * time.Minute)
	for email, ips := range info.devices {
		for ip, d := range ips {
			if d.active == 0 && (d.lastSeen.IsZero() || d.lastSeen.Before(cutoff)) {
				if d.pending == 0 {
					delete(ips, ip)
				}
				continue
			}
			users = append(users, api.OnlineUser{UID: d.uid, IP: ip})
		}
		if len(ips) == 0 {
			delete(info.devices, email)
			if _, exists := info.users[email]; !exists {
				delete(info.buckets, email)
			}
		}
	}
	info.mu.Unlock()
	// Multiple credential generations may share the same user and IP.
	// Only the snapshot is needed for sorting and deduplication.
	slices.SortFunc(users, func(a, b api.OnlineUser) int {
		if order := cmp.Compare(a.UID, b.UID); order != 0 {
			return order
		}
		return cmp.Compare(a.IP, b.IP)
	})
	users = slices.Compact(users)
	return &users, nil
}

// Redis evaluates expiry, cardinality and admission in one atomic operation.
// Leases use Redis time so nodes with different wall clocks agree.
const admitIPSource = `
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local ttl = tonumber(ARGV[2])
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now - ttl)
if not redis.call('ZSCORE', KEYS[1], ARGV[1]) and redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[3]) then
  return 0
end
redis.call('ZADD', KEYS[1], now, ARGV[1])
redis.call('PEXPIRE', KEYS[1], ttl)
return 1
`

var admitIP = redis.NewScript(admitIPSource)

func (info *InboundInfo) lease(parent context.Context, email, ip string, limit int) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, time.Duration(info.global.Timeout)*time.Second)
	defer cancel()
	key, err := info.leaseKey(email)
	if err != nil {
		return false, err
	}
	result, err := admitIP.Run(ctx, info.redis, []string{key}, ip, int64(info.global.Expiry)*1000, limit).Int()
	return result == 1, err
}

func (info *InboundInfo) leaseKey(email string) (string, error) {
	// Credential generations share one global identity per namespace and UID.
	identity := email[strings.LastIndexByte(email, '|')+1:]
	uid, err := strconv.Atoi(identity)
	if err != nil || uid <= 0 {
		return "", errors.New("invalid device-limit user identity")
	}
	hash := sha256.Sum256([]byte(info.global.Namespace + "|" + identity))
	return fmt.Sprintf("relay-node:devices:%x", hash), nil
}

func (info *InboundInfo) refreshLeases(ctx context.Context) {
	defer close(info.done)
	ticker := time.NewTicker(time.Duration(info.global.Expiry) * time.Second / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info.renewLeases(ctx, time.Now())
		}
	}
}

// Recheck after at most five seconds even if Redis was restarted and
// discarded all leases. Never reuse a grant for more than one renewal period.
func (info *InboundInfo) leaseDeadline(start time.Time) time.Time {
	return start.Add(min(5*time.Second, time.Duration(info.global.Expiry)*time.Second/3))
}

type leaseRenewal struct {
	epoch     uint64
	email, ip string
	limit     int
	device    *device
}

func (info *InboundInfo) renewLeases(ctx context.Context, now time.Time) {
	var active []leaseRenewal
	info.mu.Lock()
	for email, ips := range info.devices {
		u, exists := info.users[email]
		if !exists || u.DeviceLimit <= 0 {
			continue
		}
		for ip, d := range ips {
			if d.active > 0 {
				active = append(active, leaseRenewal{d.epoch, email, ip, u.DeviceLimit, d})
			}
		}
	}
	info.mu.Unlock()
	const batchSize = 128
	for start := 0; start < len(active); start += batchSize {
		if ctx.Err() != nil {
			return
		}
		batch := active[start:min(start+batchSize, len(active))]
		requestCtx, cancel := context.WithTimeout(ctx, time.Duration(info.global.Timeout)*time.Second)
		pipe := info.redis.Pipeline()
		commands := make([]*redis.Cmd, len(batch))
		var firstError error
		failed := 0
		for i, lease := range batch {
			key, err := info.leaseKey(lease.email)
			if err != nil {
				failed++
				if firstError == nil {
					firstError = err
				}
				continue
			}
			// EVAL avoids an ambiguous NOSCRIPT retry if Redis restarted between
			// batches. Each user's admission remains one atomic Lua operation.
			commands[i] = pipe.Eval(requestCtx, admitIPSource, []string{key}, lease.ip, int64(info.global.Expiry)*1000, lease.limit)
		}
		_, _ = pipe.Exec(requestCtx) // Inspect each command, including partial successes.
		cancel()
		if ctx.Err() != nil {
			return
		}
		for i, command := range commands {
			if command == nil {
				continue
			}
			result, err := command.Int()
			if err != nil {
				failed++
				if firstError == nil {
					firstError = err
				}
				continue
			}
			info.applyRenewal(batch[i], result == 1, now)
		}
		if failed > 0 {
			log.WithError(firstError).WithField("failed_leases", failed).Warn("Could not renew global device leases")
		}
	}
}

func (info *InboundInfo) applyRenewal(lease leaseRenewal, allowed bool, now time.Time) {
	var callbacks []func()
	warn := false
	info.mu.Lock()
	d := info.devices[lease.email][lease.ip]
	_, exists := info.users[lease.email]
	if d != lease.device || !exists || info.closed || d.epoch != lease.epoch || d.active == 0 {
		info.mu.Unlock()
		return
	}
	if allowed {
		d.deniedSince, d.revoked = time.Time{}, false
		d.verifiedUntil = info.leaseDeadline(now)
	} else {
		d.epoch++
		d.verifiedUntil = time.Time{}
		if d.deniedSince.IsZero() {
			d.deniedSince = now
			warn = true
		}
		if info.global.LeaseLossPolicy == "disconnect" && !d.revoked && now.Sub(d.deniedSince) >= time.Duration(info.global.LeaseLossGrace)*time.Second {
			d.revoked = true
			for r := range d.reservations {
				callbacks = append(callbacks, r.cancel)
			}
		}
	}
	info.mu.Unlock()
	if warn {
		log.WithFields(log.Fields{"uid": lease.device.uid, "policy": info.global.LeaseLossPolicy}).Warn("Global device lease renewal denied")
	}
	for _, cancel := range callbacks {
		cancel()
	}
}
