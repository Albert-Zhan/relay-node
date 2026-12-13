// Package managedcert stores validated, immutable panel certificate generations.
package managedcert

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

type Material struct {
	CertFile, KeyFile string
	Status            api.CertificateStatus
	Warning           string
}

func Validate(bundle *api.CertificateBundle, ref *api.CertificateReference, now time.Time) error {
	if bundle == nil || ref == nil || bundle.ID != ref.ID || bundle.Revision == 0 || len(bundle.Fullchain) > 128<<10 || len(bundle.PrivateKey) > 32<<10 {
		return errors.New("invalid managed certificate metadata")
	}
	pair, err := tls.X509KeyPair([]byte(bundle.Fullchain), []byte(bundle.PrivateKey))
	if err != nil || len(pair.Certificate) == 0 {
		return errors.New("managed certificate and private key are invalid")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.IsCA || now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) || leaf.VerifyHostname(ref.ServerName) != nil {
		return errors.New("managed certificate is expired, not yet valid or does not cover the TLS server name")
	}
	if len(leaf.ExtKeyUsage) > 0 {
		server := false
		for _, usage := range leaf.ExtKeyUsage {
			if usage == x509.ExtKeyUsageAny || usage == x509.ExtKeyUsageServerAuth {
				server = true
			}
		}
		if !server {
			return errors.New("certificate does not permit TLS server authentication")
		}
	}
	sum := sha256.Sum256(leaf.Raw)
	if hex.EncodeToString(sum[:]) != bundle.Fingerprint || !leaf.NotAfter.Equal(bundle.NotAfter) {
		return errors.New("managed certificate fingerprint or expiry mismatch")
	}
	for i := 1; i < len(pair.Certificate); i++ {
		child, e := x509.ParseCertificate(pair.Certificate[i-1])
		if e != nil {
			return errors.New("invalid certificate chain")
		}
		parent, e := x509.ParseCertificate(pair.Certificate[i])
		if e != nil || child.CheckSignatureFrom(parent) != nil {
			return errors.New("invalid certificate chain")
		}
	}
	return nil
}
func Resolve(directory string, ref *api.CertificateReference, client api.CertificateClient) (Material, error) {
	var empty Material
	// Each node/panel owns a separate directory, so identifiers cannot collide.
	read := func() (*api.CertificateBundle, error) {
		var b api.CertificateBundle
		raw, err := os.ReadFile(filepath.Join(directory, "current.json"))
		if err != nil || len(raw) > 256<<10 {
			return nil, errors.New("no cached certificate")
		}
		if json.Unmarshal(raw, &b) != nil || Validate(&b, ref, time.Now()) != nil {
			return nil, errors.New("cached certificate is not usable")
		}
		return &b, nil
	}
	cached, _ := read()
	bundle := cached
	warning := ""
	if cached == nil || cached.Revision < ref.Revision {
		next, err := client.GetCertificate(ref)
		if err == nil {
			err = Validate(next, ref, time.Now())
			if err == nil && (next.Revision < ref.Revision || cached != nil && next.Revision < cached.Revision) {
				err = errors.New("managed certificate revision regressed")
			}
		}
		if err != nil {
			if cached == nil {
				var pending *api.CertificatePendingError
				if errors.As(err, &pending) {
					return empty, pending
				}
				return empty, &api.CertificatePendingError{Reason: err.Error()}
			}
			warning = err.Error()
		} else {
			bundle = next
		}
	}
	if bundle == nil {
		return empty, &api.CertificatePendingError{}
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return empty, errors.New("could not create managed certificate cache")
	}
	generation := filepath.Join(directory, fmt.Sprintf("%d-%d", bundle.ID, bundle.Revision))
	certPath, keyPath := filepath.Join(generation, "fullchain.pem"), filepath.Join(generation, "privkey.pem")
	generationValid := func() bool {
		cert, e1 := os.ReadFile(certPath)
		key, e2 := os.ReadFile(keyPath)
		return e1 == nil && e2 == nil && string(cert) == bundle.Fullchain && string(key) == bundle.PrivateKey
	}
	if !generationValid() {
		stage, err := os.MkdirTemp(directory, ".stage-")
		if err != nil {
			return empty, err
		}
		defer os.RemoveAll(stage)
		if err = os.WriteFile(filepath.Join(stage, "fullchain.pem"), []byte(bundle.Fullchain), 0600); err != nil {
			return empty, err
		}
		if err = os.WriteFile(filepath.Join(stage, "privkey.pem"), []byte(bundle.PrivateKey), 0600); err != nil {
			return empty, err
		}
		// Repair an incomplete generation without exposing a mismatched pair.
		if _, err := os.Stat(generation); err == nil {
			broken, err := os.MkdirTemp(directory, ".broken-")
			if err != nil {
				return empty, err
			}
			os.Remove(broken)
			if err = os.Rename(generation, broken); err != nil {
				return empty, err
			}
			defer os.RemoveAll(broken)
		}
		if err = os.Rename(stage, generation); err != nil && !generationValid() {
			return empty, err
		}
	}
	material := Material{Warning: warning, CertFile: certPath, KeyFile: keyPath, Status: api.CertificateStatus{ExpiresAt: bundle.NotAfter, ID: bundle.ID, Revision: bundle.Revision, Fingerprint: bundle.Fingerprint, Status: "applied"}}
	if cached != nil && *cached == *bundle {
		return material, nil
	}
	// A single atomic manifest keeps certificate and key generations together.
	raw, err := json.Marshal(bundle)
	if err != nil {
		return empty, err
	}
	f, err := os.CreateTemp(directory, ".current-")
	if err != nil {
		return empty, err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(raw); err != nil {
		f.Close()
		return empty, err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return empty, err
	}
	if err = f.Close(); err != nil {
		return empty, err
	}
	if err = os.Rename(name, filepath.Join(directory, "current.json")); err != nil {
		return empty, err
	}
	// There is no live dependency on the files after the core loads the pair.
	// Keep the current generation and the most recent rollback copy.
	if err := pruneGenerations(directory, filepath.Base(generation)); err != nil {
		material.Warning = "could not remove an obsolete managed certificate generation"
	}
	return material, nil
}

var generationName = regexp.MustCompile(`^[1-9][0-9]*-[1-9][0-9]*$`)

func pruneGenerations(directory, current string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	var old []os.FileInfo
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == current || !generationName.MatchString(entry.Name()) {
			continue
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		old = append(old, info)
	}
	slices.SortFunc(old, func(a, b os.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	for i, item := range old {
		if i == 0 {
			continue
		}
		dir := filepath.Join(directory, item.Name())
		// Only delete files owned by the cache. Never recursively delete a directory.
		for _, file := range []string{"privkey.pem", "fullchain.pem", ""} {
			if e := os.Remove(filepath.Join(dir, file)); e != nil && !os.IsNotExist(e) {
				return e
			}
		}
	}
	return nil
}
