package egress

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/serial"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/routing"
	"github.com/xtls/xray-core/infra/conf"
)

type target struct {
	probeAfter time.Time
	id         uint64
	udp        bool
	fallback   string
	health     atomic.Pointer[Health]
}
type binding struct {
	config       Config
	inbound      string
	tags         map[uint64]string
	asset        string
	allowPrivate bool
	block        string
}
type view struct {
	targets      map[string]*target
	managed      map[string]bool
	allowPrivate map[string]bool
}
type retired struct {
	tag string
	at  time.Time
}

// Manager owns all managed rules in a core. Routing readers use immutable
// snapshots; publication never removes another node's rules.
type Manager struct {
	mu             sync.Mutex
	leaseMu        sync.Mutex
	leases         map[string]int
	server         *core.Instance
	router         routing.Router
	out            outbound.Manager
	base           *conf.RouterConfig
	conflict       bool
	bindings       map[string]binding
	retired        []retired
	current        atomic.Pointer[view]
	probeSlots     chan struct{}
	probeTLSConfig *tls.Config
}

func NewManager(server *core.Instance, base *conf.RouterConfig, conflict bool) *Manager {
	m := &Manager{server: server, router: server.GetFeature(routing.RouterType()).(routing.Router), out: server.GetFeature(outbound.ManagerType()).(outbound.Manager), base: base, conflict: conflict, bindings: map[string]binding{}, leases: map[string]int{}, probeSlots: make(chan struct{}, 1)}
	m.current.Store(&view{targets: map[string]*target{}, managed: map[string]bool{}, allowPrivate: map[string]bool{}})
	return m
}

func BuildOutbound(o Outbound, tag string) (*core.OutboundHandlerConfig, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	settings := map[string]any{"address": o.Address, "port": o.Port}
	raw := map[string]any{"protocol": o.Protocol, "tag": tag, "settings": settings, "targetStrategy": "AsIs"}
	if o.Protocol == "socks" {
		if o.Username != "" {
			settings["user"], settings["pass"] = o.Username, o.Password
		}
	} else {
		settings["id"], settings["encryption"] = o.UUID, "none"
		if o.Flow != "" {
			settings["flow"] = o.Flow
		}
		stream := map[string]any{"network": "tcp", "security": o.Security}
		if o.Security == "tls" {
			stream["tlsSettings"] = map[string]any{"serverName": o.ServerName}
		} else {
			stream["realitySettings"] = map[string]any{"serverName": o.ServerName, "publicKey": o.PublicKey, "shortId": o.ShortID, "fingerprint": o.Fingerprint}
		}
		raw["streamSettings"] = stream
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var config conf.OutboundDetourConfig
	if json.Unmarshal(data, &config) != nil {
		return nil, errors.New("invalid outbound configuration")
	}
	result, err := config.Build()
	if err != nil {
		return nil, errors.New("outbound configuration rejected by core")
	}
	return result, nil
}

func (m *Manager) add(config *core.OutboundHandlerConfig) error {
	if m.out.GetHandler(config.Tag) != nil {
		return errors.New("outbound already installed")
	}
	obj, e := core.CreateObject(m.server, config)
	if e != nil {
		return errors.New("cannot construct outbound")
	}
	h, ok := obj.(outbound.Handler)
	if !ok {
		return errors.New("invalid outbound handler")
	}
	if e = m.out.AddHandler(context.Background(), h); e != nil {
		if m.out.RemoveHandler(context.Background(), config.Tag) == nil {
			h.Close()
		} else {
			m.retired = append(m.retired, retired{config.Tag, time.Now().Add(-6 * time.Minute)})
		}
		return errors.New("cannot install outbound")
	}
	return nil
}
func (m *Manager) remove(tag string) bool {
	h := m.out.GetHandler(tag)
	if h == nil {
		return true
	}
	if m.out.RemoveHandler(context.Background(), tag) != nil {
		return false
	}
	h.Close()
	return true
}

// Validate compiles a candidate before any listener is replaced. Installation
// waits until the node's own default outbound exists.
func (m *Manager) Validate(ctx context.Context, key, inbound string, config Config, allowPrivate bool) error {
	config = config.Clone()
	if err := config.Validate(); err != nil {
		return err
	}
	if !config.Enabled {
		return nil
	}
	if m.conflict {
		return errors.New("managed routing conflicts with local routing or outbound configuration")
	}
	asset, err := prepareAsset(ctx, config.Geosite)
	if err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(key))
	prefix := "managed-" + hex.EncodeToString(hash[:8]) + "-" + config.Revision()[:16] + "-"
	b := binding{config: config, inbound: inbound, tags: map[uint64]string{0: inbound}, block: prefix + "block", asset: asset, allowPrivate: allowPrivate}
	for _, o := range config.Outbounds {
		tag := prefix + strconv.FormatUint(o.ID, 10)
		b.tags[o.ID] = tag
		if _, err = BuildOutbound(o, tag); err != nil {
			return err
		}
	}
	_, err = m.buildRules(map[string]binding{key: b})
	return err
}

func (m *Manager) Apply(ctx context.Context, key, inbound string, config Config, allowPrivate bool) error {
	config = config.Clone()
	if err := config.Validate(); err != nil {
		return err
	}
	if config.Enabled && m.conflict {
		return errors.New("managed routing conflicts with local routing or outbound configuration")
	}
	m.mu.Lock()
	previousBinding, exists := m.bindings[key]
	unchanged := exists && previousBinding.config.Revision() == config.Revision() && previousBinding.inbound == inbound && previousBinding.allowPrivate == allowPrivate
	m.mu.Unlock()
	if unchanged || !config.Enabled && !exists {
		return nil
	}
	asset, err := prepareAsset(ctx, config.Geosite)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.bindings[key]; ok && old.config.Revision() == config.Revision() && old.inbound == inbound && old.allowPrivate == allowPrivate {
		return nil
	}
	m.collectRetired()
	if len(m.retired) > 512 {
		return errors.New("too many draining outbounds; wait for active connections")
	}
	hash := sha256.Sum256([]byte(key))
	prefix := "managed-" + hex.EncodeToString(hash[:8]) + "-" + config.Revision()[:16] + "-"
	next := binding{config: config, inbound: inbound, tags: map[uint64]string{0: inbound}, asset: asset, allowPrivate: allowPrivate}
	installed := []string{}
	cleanup := func() {
		for _, tag := range installed {
			if !m.remove(tag) {
				m.retired = append(m.retired, retired{tag, time.Now().Add(-6 * time.Minute)})
			}
		}
	}
	if config.Enabled {
		blockTag := prefix + "block"
		next.block = blockTag
		if m.out.GetHandler(blockTag) == nil {
			b := conf.OutboundDetourConfig{Tag: blockTag, Protocol: "blackhole"}
			built, e := b.Build()
			if e != nil {
				return e
			}
			if e = m.add(built); e != nil {
				return e
			}
			installed = append(installed, blockTag)
		}
		for _, o := range config.Outbounds {
			tag := prefix + strconv.FormatUint(o.ID, 10)
			next.tags[o.ID] = tag
			if m.out.GetHandler(tag) != nil {
				continue
			}
			built, e := BuildOutbound(o, tag)
			if e != nil {
				cleanup()
				return e
			}
			if e = m.add(built); e != nil {
				cleanup()
				return e
			}
			installed = append(installed, tag)
		}
	}
	all := make(map[string]binding, len(m.bindings)+1)
	for k, v := range m.bindings {
		all[k] = v
	}
	if config.Enabled {
		all[key] = next
	} else {
		delete(all, key)
	}
	routerConfig, err := m.compile(all)
	if err != nil {
		cleanup()
		return err
	}
	previous := m.current.Load()
	snapshot := &view{targets: map[string]*target{}, managed: map[string]bool{}, allowPrivate: map[string]bool{}}
	for _, b := range all {
		snapshot.managed[b.inbound] = true
		snapshot.allowPrivate[b.inbound] = b.allowPrivate
		for _, o := range b.config.Outbounds {
			tag := b.tags[o.ID]
			t := previous.targets[tag]
			fallback := ""
			if b.config.FailurePolicy == "direct" {
				fallback = b.inbound
			}
			if t == nil || t.fallback != fallback {
				nextTarget := &target{id: o.ID, udp: o.UDP, fallback: fallback, probeAfter: time.Now().Add(time.Duration(15+hash[0]%45) * time.Second)}
				if t != nil {
					nextTarget.health.Store(t.health.Load())
					nextTarget.probeAfter = t.probeAfter
				}
				t = nextTarget
			}
			snapshot.targets[tag] = t
		}
	}
	// Publish policy gates before making new outbound tags reachable. Retain
	// gates for draining handlers so an in-flight old routing decision is safe.
	for tag, t := range previous.targets {
		if snapshot.targets[tag] == nil {
			snapshot.targets[tag] = t
		}
	}
	transition := &view{targets: snapshot.targets, managed: map[string]bool{}, allowPrivate: map[string]bool{}}
	for tag, v := range previous.managed {
		transition.managed[tag] = v
		transition.allowPrivate[tag] = previous.allowPrivate[tag]
	}
	for tag, v := range snapshot.managed {
		transition.managed[tag] = v
		transition.allowPrivate[tag] = snapshot.allowPrivate[tag]
	}
	m.current.Store(transition)
	if err = m.router.AddRule(serial.ToTypedMessage(routerConfig), false); err != nil {
		m.current.Store(previous)
		cleanup()
		return errors.New("routing installation failed")
	}

	if old, ok := m.bindings[key]; ok {
		used := map[string]bool{}
		for _, b := range all {
			for id, tag := range b.tags {
				if id != 0 {
					used[tag] = true
				}
			}
			used[m.blockTag(b)] = true
		}
		for id, tag := range old.tags {
			if id != 0 && !used[tag] {
				m.retired = append(m.retired, retired{tag, time.Now()})
			}
		}
		if tag := m.blockTag(old); !used[tag] {
			m.retired = append(m.retired, retired{tag, time.Now()})
		}
	}
	m.bindings = all
	m.current.Store(snapshot)
	return nil
}

func (m *Manager) blockTag(b binding) string {
	return b.block
}

func (m *Manager) compile(all map[string]binding) (*routerConfig, error) {
	return m.buildRules(all)
}

// Resolve applies measured fallback before any bytes are sent. Unknown or stale
// health attempts the selected proxy; it never silently falls back to direct.
func (m *Manager) Resolve(tag string, udp bool) (string, bool) {
	t := m.current.Load().targets[tag]
	if t == nil {
		return tag, true
	}
	if udp && !t.udp {
		return "", false
	}
	if h := t.health.Load(); h != nil && time.Since(time.Unix(h.CheckedAt, 0)) < 6*time.Minute && !h.Ready {
		if t.fallback != "" {
			return t.fallback, true
		}
		return "", false
	}
	return tag, true
}

func (m *Manager) Acquire(tag string) func() {
	m.leaseMu.Lock()
	m.leases[tag]++
	m.leaseMu.Unlock()
	return func() { m.leaseMu.Lock(); m.leases[tag]--; m.leaseMu.Unlock() }
}
func (m *Manager) collectRetired() {
	keep := m.retired[:0]
	removed := map[string]bool{}
	for _, r := range m.retired {
		current := false
		for _, b := range m.bindings {
			if b.block == r.tag {
				current = true
			}
			for id, tag := range b.tags {
				if id != 0 && tag == r.tag {
					current = true
				}
			}
		}
		if current {
			continue
		}
		m.leaseMu.Lock()
		active := m.leases[r.tag] > 0
		m.leaseMu.Unlock()
		if time.Since(r.at) < 5*time.Minute || active {
			keep = append(keep, r)
		} else {
			if m.remove(r.tag) {
				removed[r.tag] = true
			} else {
				keep = append(keep, r)
			}
		}
	}
	m.retired = keep
	if len(removed) > 0 {
		old := m.current.Load()
		next := &view{targets: map[string]*target{}, managed: old.managed, allowPrivate: old.allowPrivate}
		for tag, t := range old.targets {
			if !removed[tag] {
				next.targets[tag] = t
			}
		}
		m.current.Store(next)
	}
}

func (m *Manager) Guard(inbound string, destinations ...xnet.Destination) bool {
	v := m.current.Load()
	if !v.managed[inbound] || v.allowPrivate[inbound] {
		return true
	}
	for _, d := range destinations {
		if d.Address == nil {
			continue
		}
		if d.Address.Family().IsIP() {
			if ip, ok := netip.AddrFromSlice(d.Address.IP()); ok && PrivateIP(ip) {
				return false
			}
		} else {
			host := strings.TrimSuffix(strings.ToLower(d.Address.Domain()), ".")
			if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
				return false
			}
		}
	}
	return true
}

func (m *Manager) Health(key string) []Health {
	m.mu.Lock()
	b, ok := m.bindings[key]
	m.mu.Unlock()
	if !ok {
		return []Health{}
	}
	v := m.current.Load()
	rows := []Health{}
	for _, o := range b.config.Outbounds {
		if t := v.targets[b.tags[o.ID]]; t != nil {
			if h := t.health.Load(); h != nil {
				rows = append(rows, *h)
			}
		}
	}
	return rows
}

func (m *Manager) Check(ctx context.Context, key string) {
	checked := 0
	m.mu.Lock()
	m.collectRetired()
	b, ok := m.bindings[key]
	m.mu.Unlock()
	if !ok {
		return
	}
	for _, o := range b.config.Outbounds {
		if checked >= 2 {
			return
		}
		tag := b.tags[o.ID]
		t := m.current.Load().targets[tag]
		if t == nil || time.Now().Before(t.probeAfter) {
			continue
		}
		if old := t.health.Load(); old != nil && time.Since(time.Unix(old.CheckedAt, 0)) < 5*time.Minute {
			continue
		}
		select {
		case m.probeSlots <- struct{}{}:
		default:
			return
		}
		h := m.probeHTTP(ctx, tag, o.ID, ProbeURL)
		<-m.probeSlots
		checked++
		if ctx.Err() != nil {
			return
		}
		t.health.Store(&h)
	}
}

func (m *Manager) Probe(ctx context.Context, job ProbeJob) Health {
	h := Health{OutboundID: job.Outbound.ID, CheckedAt: time.Now().Unix(), Error: "probe_configuration_failed"}
	if ValidateProbeURL(job.URL) != nil {
		return h
	}
	config, err := BuildOutbound(job.Outbound, "probe-"+job.ID)
	if err != nil {
		return h
	}
	m.mu.Lock()
	err = m.add(config)
	m.mu.Unlock()
	if err != nil {
		return h
	}
	defer func() {
		m.mu.Lock()
		if !m.remove(config.Tag) {
			m.retired = append(m.retired, retired{config.Tag, time.Now().Add(-6 * time.Minute)})
		}
		m.mu.Unlock()
	}()
	return m.probeTag(ctx, config.Tag, job.Outbound.ID, job.URL)
}

func (m *Manager) probeTag(parent context.Context, tag string, id uint64, targetURL string) Health {
	select {
	case m.probeSlots <- struct{}{}:
		defer func() { <-m.probeSlots }()
	case <-parent.Done():
		return Health{OutboundID: id, CheckedAt: time.Now().Unix(), Error: "probe_timeout"}
	}
	return m.probeHTTP(parent, tag, id, targetURL)
}

func (m *Manager) probeHTTP(parent context.Context, tag string, id uint64, targetURL string) Health {
	h := Health{OutboundID: id, CheckedAt: time.Now().Unix(), Error: "probe_failed"}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSClientConfig: m.probeTLSConfig, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 5 * time.Second, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("probe target DNS failed")
		}
		for _, ip := range ips {
			if PrivateIP(ip) {
				return nil, errors.New("private probe target")
			}
		}
		p, err := strconv.Atoi(port)
		if err != nil {
			return nil, err
		}
		ctx = session.SetForcedOutboundTagToContext(ctx, tag)
		return core.Dial(ctx, m.server, xnet.TCPDestination(xnet.ParseAddress(host), xnet.Port(p)))
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return h
	}
	start := time.Now()
	response, err := client.Do(req)
	h.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		if ctx.Err() != nil {
			h.Error = "probe_timeout"
		}
		return h
	}
	defer response.Body.Close()
	h.HTTPStatus = response.StatusCode
	n, err := io.Copy(io.Discard, io.LimitReader(response.Body, (256<<10)+1))
	if err != nil || n > 256<<10 {
		h.Error = "probe_response_failed"
		return h
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		h.Error = "probe_http_status"
		return h
	}
	h.Ready = true
	h.Error = ""
	return h
}

// PublicDial pins DNS resolution for downloads and rejects private destinations.
func PublicDial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, errors.New("empty DNS result")
	}
	for _, ip := range ips {
		if PrivateIP(ip) {
			return nil, errors.New("private address")
		}
	}
	return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
}

func prepareAsset(ctx context.Context, asset *Asset) (string, error) {
	if asset == nil {
		return "", nil
	}
	root := os.Getenv("XRAY_LOCATION_ASSET")
	if root == "" {
		root = "."
	}
	rel := filepath.Join("egress-assets", asset.SHA256+".dat")
	path := filepath.Join(root, rel)
	check := func(path string) bool {
		f, e := os.Open(path)
		if e != nil {
			return false
		}
		defer f.Close()
		sum := sha256.New()
		n, e := io.Copy(sum, io.LimitReader(f, (16<<20)+1))
		return e == nil && n <= 16<<20 && hex.EncodeToString(sum.Sum(nil)) == asset.SHA256
	}
	if check(path) {
		return filepath.ToSlash(rel), nil
	}
	if e := os.MkdirAll(filepath.Dir(path), 0750); e != nil {
		return "", errors.New("cannot create asset directory")
	}
	tmp, e := os.CreateTemp(filepath.Dir(path), "asset-*")
	if e != nil {
		return "", errors.New("cannot prepare geosite asset")
	}
	name := tmp.Name()
	defer os.Remove(name)
	var input io.ReadCloser
	if check(filepath.Join(root, "geosite.dat")) {
		input, e = os.Open(filepath.Join(root, "geosite.dat"))
	} else {
		if asset.URL == "" {
			tmp.Close()
			return "", errors.New("pinned geosite asset is missing")
		}
		transport := &http.Transport{Proxy: nil, DialContext: PublicDial}
		defer transport.CloseIdleConnections()
		client := &http.Client{Timeout: 30 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
		if err != nil {
			tmp.Close()
			return "", errors.New("invalid asset request")
		}
		res, err := client.Do(req)
		if err != nil {
			tmp.Close()
			return "", errors.New("geosite download failed")
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			tmp.Close()
			return "", errors.New("geosite download rejected")
		}
		input = res.Body
	}
	if e != nil {
		tmp.Close()
		return "", errors.New("cannot read geosite asset")
	}
	defer input.Close()
	n, e := io.Copy(tmp, io.LimitReader(input, (16<<20)+1))
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if e != nil || n > 16<<20 || syncErr != nil || closeErr != nil || !check(name) {
		return "", errors.New("geosite asset size or checksum mismatch")
	}
	if e = os.Rename(name, path); e != nil {
		return "", errors.New("cannot activate geosite asset")
	}
	return filepath.ToSlash(rel), nil
}
