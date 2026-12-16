package managedcert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"github.com/Albert-Zhan/relay-node/api"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type fixtureClient struct {
	bundle *api.CertificateBundle
	err    error
	calls  int
}

func (c *fixtureClient) GetCertificate(*api.CertificateReference) (*api.CertificateBundle, error) {
	c.calls++
	return c.bundle, c.err
}
func (*fixtureClient) ReportCertificateStatus(api.CertificateStatus) error { return nil }
func fixtureBundle(t *testing.T, revision uint64, expires time.Time) *api.CertificateBundle {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(int64(revision)), DNSNames: []string{"node.example.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: expires.UTC().Truncate(time.Second), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := x509.MarshalPKCS8PrivateKey(key)
	sum := sha256.Sum256(der)
	return &api.CertificateBundle{ID: 1, Revision: revision, Fingerprint: hex.EncodeToString(sum[:]), NotAfter: template.NotAfter, Fullchain: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))}
}
func TestCacheRotationRecoveryAndFailure(t *testing.T) {
	dir := t.TempDir()
	ref := &api.CertificateReference{Source: "panel", ID: 1, Revision: 1, ServerName: "node.example.test"}
	client := &fixtureClient{bundle: fixtureBundle(t, 1, time.Now().Add(time.Hour))}
	first, err := Resolve(dir, ref, client)
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "current.json")
	stat, _ := os.Stat(manifest)
	second, err := Resolve(dir, ref, client)
	if err != nil || second != first || client.calls != 1 {
		t.Fatalf("cache miss: %v %d", err, client.calls)
	}
	stat2, _ := os.Stat(manifest)
	if !stat.ModTime().Equal(stat2.ModTime()) {
		t.Fatal("unchanged manifest rewritten")
	}
	os.Remove(first.KeyFile)
	if _, err = Resolve(dir, ref, client); err != nil {
		t.Fatal("repair", err)
	}
	if _, err = os.Stat(first.KeyFile); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{manifest, first.CertFile, first.KeyFile} {
		s, _ := os.Stat(name)
		if s.Mode().Perm()&0077 != 0 {
			t.Fatal("public material", name)
		}
	}
	ref.Revision = 2
	client.err = errors.New("panel offline")
	old, err := Resolve(dir, ref, client)
	if err != nil || old.Status.Revision != 1 {
		t.Fatal("did not preserve old cert", err)
	}
	client.err = nil
	client.bundle = fixtureBundle(t, 2, time.Now().Add(time.Hour))
	newer, err := Resolve(dir, ref, client)
	if err != nil || newer.Status.Revision != 2 || newer.CertFile == first.CertFile {
		t.Fatal("rotation", err)
	}
	if _, err = os.Stat(first.CertFile); err != nil {
		t.Fatal("previous immutable generation deleted")
	}
	ref.ID = 2
	client.err = errors.New("offline")
	if _, err = Resolve(dir, ref, client); err == nil {
		t.Fatal("cross-profile fallback")
	}
}
func TestPendingAndRejectedMaterial(t *testing.T) {
	ref := &api.CertificateReference{ID: 1, Revision: 1, ServerName: "node.example.test"}
	for _, bundle := range []*api.CertificateBundle{nil, fixtureBundle(t, 1, time.Now().Add(-time.Minute)), fixtureBundle(t, 1, time.Now().Add(time.Hour))} {
		if bundle != nil && bundle.NotAfter.After(time.Now()) {
			bundle.Fingerprint = "incorrect"
		}
		_, err := Resolve(t.TempDir(), ref, &fixtureClient{bundle: bundle})
		var pending *api.CertificatePendingError
		if !errors.As(err, &pending) {
			t.Fatalf("expected pending, got %v", err)
		}
	}
}

func TestCacheRetainsCurrentAndPreviousGeneration(t *testing.T) {
	dir := t.TempDir()
	ref := &api.CertificateReference{ID: 1, ServerName: "node.example.test"}
	for i := uint64(1); i <= 4; i++ {
		ref.Revision = i
		b := fixtureBundle(t, i, time.Now().Add(time.Hour))
		m, err := Resolve(dir, ref, &fixtureClient{bundle: b})
		if err != nil || !m.Status.ExpiresAt.Equal(b.NotAfter) {
			t.Fatal(err)
		}
		stamp := time.Unix(int64(i), 0)
		if err := os.Chtimes(filepath.Dir(m.KeyFile), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"1-1", "1-2", "1-3", "1-4"} {
		_, err := os.Stat(filepath.Join(dir, n, "privkey.pem"))
		if (err == nil) != (n == "1-3" || n == "1-4") {
			t.Fatal("unexpected retention", n, err)
		}
	}
}
