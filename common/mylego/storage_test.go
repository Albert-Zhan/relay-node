package mylego

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestLocalRenewalSkipsNetworkAndAccountSetup(t *testing.T) {
	const domain = "test.example"
	l := &LegoCMD{path: t.TempDir(), C: &CertConfig{CertDomain: domain, CertMode: "dns", Provider: "invalid"}}
	storage := NewCertificatesStorage(l.path)
	if err := storage.CreateRootFolder(); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{domain}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(60 * 24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	rawKey, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if err = storage.WriteFile(domain, ".key", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: rawKey})); err != nil {
		t.Fatal(err)
	}
	if err = storage.WriteFile(domain, ".crt", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		t.Fatal(err)
	}
	if _, _, renewed, err := l.RenewCert(); err != nil || renewed {
		t.Fatalf("unexpected renewal: %t %v", renewed, err)
	}
	if _, err = os.Stat(filepath.Join(l.path, "accounts")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unnecessary ACME account setup")
	}
	if err = storage.WriteFile(domain, ".crt", []byte("invalid PEM")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = l.RenewCert(); err == nil {
		t.Fatal("invalid bundle accepted")
	}
}

func TestAccountErrorsDoNotOverwriteExistingState(t *testing.T) {
	l := &LegoCMD{path: t.TempDir(), C: &CertConfig{Email: "node@example.test"}}
	s, err := NewAccountsStorage(l)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.account(l.C.Email); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatal("account key accessible to other users")
	}
	if err = os.WriteFile(s.keyPath, []byte("not a key"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.account(l.C.Email); err == nil {
		t.Fatal("corrupt key accepted")
	}
	if err = os.WriteFile(s.accountFilePath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(s.keyPath); err != nil {
		t.Fatal(err)
	}
	if _, err = s.account(l.C.Email); err == nil {
		t.Fatal("lost key silently replaced")
	}
	if _, err = os.Stat(s.keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("unexpected key regeneration")
	}
	l.C.Email = "../invalid"
	if _, err = NewAccountsStorage(l); err == nil {
		t.Fatal("invalid account directory accepted")
	}
	if _, _, err := checkCertFile(l.path, "../invalid"); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid certificate path accepted")
	}
}
