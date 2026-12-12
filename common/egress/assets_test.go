package egress

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/xtls/xray-core/common/geodata"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/session"
	routingSession "github.com/xtls/xray-core/features/routing/session"
	"google.golang.org/protobuf/proto"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagedGeoIPCompilationAndDownloadIntegrity(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XRAY_LOCATION_ASSET", root)
	raw, err := proto.Marshal(&geodata.GeoIPList{Entry: []*geodata.GeoIP{{Code: "CN", Cidr: []*geodata.CIDR{{Ip: []byte{1, 2, 0, 0}, Prefix: 16}}}}})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])
	cfg := testRoutingConfig()
	cfg.GeoIP = &Asset{SHA256: sha, Managed: true}
	// Even an exact root-level file belongs to custom routes, not panel-managed policies.
	if err := os.WriteFile(filepath.Join(root, "geoip.dat"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareAssetKind(t.Context(), cfg.GeoIP, "geoip"); err == nil {
		t.Fatal("unmanaged root asset used before authorized download")
	}
	cfg.Rules[0].MatchType = "geoip"
	cfg.Rules[0].Value = "cn"
	var calls atomic.Int32
	open := func(context.Context, string) (io.ReadCloser, error) {
		calls.Add(1)
		return io.NopCloser(bytes.NewReader(raw)), nil
	}
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Go(func() { errs <- EnsureResources(t.Context(), cfg, open) })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("duplicate asset downloads", calls.Load())
	}
	m := testManager(t)
	if err := m.Validate(t.Context(), "node", "in", cfg, false); err != nil {
		t.Fatal(err)
	}
	if err := m.Apply(t.Context(), "node", "in", cfg, false); err != nil {
		t.Fatal(err)
	}
	route, err := m.router.PickRoute(&routingSession.Context{Inbound: &session.Inbound{Tag: "in"}, Outbound: &session.Outbound{Target: net.TCPDestination(net.ParseAddress("1.2.3.4"), 443)}})
	if err != nil || route.GetOutboundTag() == "in" {
		t.Fatal("GeoIP did not route through selected exit", err)
	}
	before := route.GetOutboundTag()
	bad := cfg.Clone()
	bad.Rules[0].Value = "missing-category"
	if m.Apply(t.Context(), "node", "in", bad, false) == nil {
		t.Fatal("missing GeoIP category accepted")
	}
	route, err = m.router.PickRoute(&routingSession.Context{Inbound: &session.Inbound{Tag: "in"}, Outbound: &session.Outbound{Target: net.TCPDestination(net.ParseAddress("1.2.3.4"), 443)}})
	if err != nil || route.GetOutboundTag() != before {
		t.Fatal("rejected candidate changed live rules")
	}
	os.Remove(filepath.Join(root, "egress-assets", sha+".dat"))
	if EnsureResources(t.Context(), cfg, func(context.Context, string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewBufferString("corrupt")), nil
	}) == nil {
		t.Fatal("wrong bytes accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "egress-assets", sha+".dat")); !os.IsNotExist(err) {
		t.Fatal("bad bytes published")
	}
}
func TestGeoCacheCleanupProtectsLiveBindings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XRAY_LOCATION_ASSET", root)
	dir := filepath.Join(root, "egress-assets")
	os.MkdirAll(dir, 0750)
	now := time.Now()
	old := now.Add(-10 * 24 * time.Hour)
	shas := []string{}
	for i := range 10 {
		sum := sha256.Sum256([]byte(fmt.Sprint(i)))
		sha := hex.EncodeToString(sum[:])
		path := filepath.Join(dir, sha+".dat")
		os.WriteFile(path, []byte("test"), 0600)
		os.Chtimes(path, old.Add(time.Duration(i)*time.Minute), old.Add(time.Duration(i)*time.Minute))
		shas = append(shas, sha)
	}
	m := &Manager{bindings: map[string]binding{"live": {config: Config{Geosite: &Asset{SHA256: shas[0]}}}}}
	if err := m.CleanupAssets(now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, shas[0]+".dat")); err != nil {
		t.Fatal("live file cleaned", err)
	}
	if _, err := os.Stat(filepath.Join(dir, shas[1]+".dat")); !os.IsNotExist(err) {
		t.Fatal("old unreferenced file retained")
	}
	if _, err := os.Stat(filepath.Join(dir, shas[9]+".dat")); err != nil {
		t.Fatal("rollback cache removed")
	}
}

func TestResourceReservationsAreIndependentAndCancelable(t *testing.T) {
	t.Setenv("XRAY_LOCATION_ASSET", t.TempDir())
	raw := []byte("geo test")
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])
	cfg := testRoutingConfig()
	cfg.GeoIP = &Asset{SHA256: sha, Managed: true}
	blocked, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	done := make(chan error, 1)
	go func() {
		done <- EnsureResources(t.Context(), cfg, func(context.Context, string) (io.ReadCloser, error) {
			close(blocked)
			<-release
			return io.NopCloser(bytes.NewReader(raw)), nil
		})
	}()
	select {
	case <-blocked:
	case e := <-done:
		t.Fatal(e)
	case <-time.After(time.Second):
		t.Fatal("download did not start")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := EnsureResources(ctx, testRoutingConfig(), nil); err != nil {
		t.Fatal(err)
	}
	if err := EnsureResources(ctx, cfg, nil); err != context.DeadlineExceeded {
		t.Fatalf("blocked waiter: %v", err)
	}
	release <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetRoot(), "egress-assets", sha+".dat"), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureResources(t.Context(), cfg, nil); err == nil {
		t.Fatal("changed cache entry was trusted")
	}
}
