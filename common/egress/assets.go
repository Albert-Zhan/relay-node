package egress

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Serializing resource mutations also prevents duplicate downloads for several
// panel nodes sharing a core. Traffic readers never acquire this lock.
var assetMu sync.Mutex

func assetRoot() string {
	root := os.Getenv("XRAY_LOCATION_ASSET")
	if root == "" {
		return "."
	}
	return root
}
func checkAsset(path, sha string) bool {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 16<<20 {
		return false
	}
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	sum := sha256.New()
	n, e := io.Copy(sum, io.LimitReader(f, (16<<20)+1))
	return e == nil && n <= 16<<20 && hex.EncodeToString(sum.Sum(nil)) == sha
}

// EnsureResources downloads only managed, SHA-pinned files through the node's
// authenticated panel client. Validation and atomic rename precede activation.
func EnsureResources(ctx context.Context, cfg Config, open func(context.Context, string) (io.ReadCloser, error)) error {
	cfg = cfg.Clone()
	if err := cfg.Validate(); err != nil {
		return err
	}
	assetMu.Lock()
	defer assetMu.Unlock()
	for _, a := range cfg.ManagedAssets() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		path := filepath.Join(assetRoot(), "egress-assets", a.SHA256+".dat")
		if checkAsset(path, a.SHA256) {
			now := time.Now()
			_ = os.Chtimes(path, now, now)
			continue
		}
		// A packaged offline file can be reused only with the exact managed digest.
		kind := "geosite"
		if cfg.GeoIP != nil && cfg.GeoIP.SHA256 == a.SHA256 {
			kind = "geoip"
		}
		var src io.ReadCloser
		var err error
		if checkAsset(filepath.Join(assetRoot(), kind+".dat"), a.SHA256) {
			src, err = os.Open(filepath.Join(assetRoot(), kind+".dat"))
		} else if open != nil {
			src, err = open(ctx, a.SHA256)
		} else {
			err = errors.New("managed Geo downloader unavailable")
		}
		if err != nil {
			return err
		}
		if err = os.MkdirAll(filepath.Dir(path), 0750); err != nil {
			src.Close()
			return errors.New("cannot create Geo cache")
		}
		f, err := os.CreateTemp(filepath.Dir(path), "asset-*")
		if err != nil {
			src.Close()
			return errors.New("cannot create Geo temporary file")
		}
		name := f.Name()
		n, copyErr := io.Copy(f, io.LimitReader(src, (16<<20)+1))
		src.Close()
		syncErr := f.Sync()
		closeErr := f.Close()
		if ctx.Err() != nil || copyErr != nil || syncErr != nil || closeErr != nil || n > 16<<20 || !checkAsset(name, a.SHA256) {
			os.Remove(name)
			return errors.New("Geo resource size or checksum rejected")
		}
		if err = os.Rename(name, path); err != nil {
			os.Remove(name)
			return errors.New("cannot activate Geo cache file")
		}
	}
	return nil
}

// CleanupAssets retains every live binding and seven days of recently used
// files, plus six newest unreferenced files for quick operator rollback.
func (m *Manager) CleanupAssets(now time.Time) error {
	assetMu.Lock()
	defer assetMu.Unlock()
	keep := map[string]bool{}
	m.mu.Lock()
	for _, b := range m.bindings {
		for _, a := range []*Asset{b.config.Geosite, b.config.GeoIP} {
			if a != nil {
				keep[a.SHA256+".dat"] = true
			}
		}
	}
	m.mu.Unlock()
	dir := filepath.Join(assetRoot(), "egress-assets")
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	type entry struct {
		name string
		at   time.Time
	}
	files := []entry{}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "asset-") {
			if now.Sub(info.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		if len(name) != 68 || !strings.HasSuffix(name, ".dat") {
			continue
		}
		sha, err := hex.DecodeString(strings.TrimSuffix(name, ".dat"))
		if err != nil || len(sha) != 32 {
			continue
		}
		files = append(files, entry{name, info.ModTime()})
	}
	slices.SortFunc(files, func(a, b entry) int { return b.at.Compare(a.at) })
	unreferenced := 0
	for _, f := range files {
		if keep[f.name] {
			continue
		}
		unreferenced++
		if unreferenced <= 6 || now.Sub(f.at) < 7*24*time.Hour {
			continue
		}
		if err := os.Remove(filepath.Join(dir, f.name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
