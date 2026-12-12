package controller

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xtls/xray-core/app/proxyman"
	ctls "github.com/xtls/xray-core/transport/internet/tls"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/mylego"
)

func TestSuspendedNodeDoesNotRebuildFromCertificateChanges(t *testing.T) {
	c := &Controller{suspended: true,
		config:   &Config{CertConfig: &mylego.CertConfig{CertMode: "file", CertFile: filepath.Join(t.TempDir(), "not-installed.pem")}},
		nodeInfo: &api.NodeInfo{NodeType: "Trojan", Port: 12345, EnableTLS: true, TransportProtocol: "tcp"}}
	if err := c.certMonitor(); err != nil {
		t.Fatal("suspended node attempted certificate work:", err)
	}
}

func TestCertificateSnapshotsValidateAndDetectRotation(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	writePair := func(serial int64) {
		t.Helper()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		template := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"localhost"}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		cert, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		encodedKey, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encodedKey}), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writePair(1)
	c := &Controller{config: &Config{ListenIP: "127.0.0.1", CertConfig: &mylego.CertConfig{CertMode: "file", CertFile: certPath, KeyFile: keyPath}}}
	node := &api.NodeInfo{NodeType: "Trojan", Port: 12345, EnableTLS: true, TransportProtocol: "tcp"}
	old, err := c.prepareNode(node, "test")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := old[0].in.ReceiverSettings.GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	security, err := raw.(*proxyman.ReceiverConfig).StreamSettings.SecuritySettings[0].GetInstance()
	if err != nil {
		t.Fatal(err)
	}
	certificate := security.(*ctls.Config).Certificate[0]
	if !certificate.OneTimeLoading || certificate.CertificatePath != "" || certificate.KeyPath != "" || certificate.OcspStapling != 0 {
		t.Fatal("mutable core certificate updater was enabled")
	}
	unchanged, err := c.prepareNode(node, "test")
	if err != nil || listenerSettingsChanged(old, unchanged) {
		t.Fatal("unchanged certificate triggered rebuild")
	}
	writePair(2)
	rotated, err := c.prepareNode(node, "test")
	if err != nil || !listenerSettingsChanged(old, rotated) {
		t.Fatal("rotated certificate was not detected")
	}
	if err := os.WriteFile(keyPath, []byte("invalid key"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.prepareNode(node, "test"); err == nil {
		t.Fatal("invalid key accepted before teardown")
	}
	if len(certificate.Certificate) == 0 || len(certificate.Key) == 0 {
		t.Fatal("cached certificate was lost")
	}
}

func TestCertificateCheckCannotActivateNodeWaitingForRouting(t *testing.T) {
	c := &Controller{waitingRouting: true,
		config:   &Config{CertConfig: &mylego.CertConfig{CertMode: "file", CertFile: filepath.Join(t.TempDir(), "not-installed.pem")}},
		nodeInfo: &api.NodeInfo{NodeType: "Trojan", Port: 12345, EnableTLS: true, TransportProtocol: "tcp"}}
	if err := c.certMonitor(); err != nil {
		t.Fatal("routing recovery must precede certificate work:", err)
	}
}
