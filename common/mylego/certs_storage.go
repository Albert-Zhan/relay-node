package mylego

import (
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"golang.org/x/net/idna"
)

// Replace individual files only after a complete write. The old account or
// certificate remains readable if writing the temporary file fails.
func writePrivateFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".acme-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	return os.Rename(f.Name(), path)
}

type CertificatesStorage struct{ rootPath string }

func NewCertificatesStorage(path string) *CertificatesStorage {
	return &CertificatesStorage{rootPath: filepath.Join(path, "certificates")}
}

func (s *CertificatesStorage) CreateRootFolder() error {
	return os.MkdirAll(s.rootPath, 0700)
}

func (s *CertificatesStorage) SaveResource(resource *certificate.Resource) error {
	if resource == nil || len(resource.Certificate) == 0 || len(resource.PrivateKey) == 0 {
		return errors.New("incomplete ACME certificate response")
	}
	metadata, err := json.Marshal(resource, jsontext.WithIndent("\t"), json.Deterministic(true))
	if err != nil {
		return err
	}
	if err = s.CreateRootFolder(); err != nil {
		return err
	}
	for _, file := range []struct {
		ext  string
		data []byte
	}{
		{".issuer.crt", resource.IssuerCertificate}, {".json", metadata}, {".key", resource.PrivateKey}, {".crt", resource.Certificate},
	} {
		if len(file.data) > 0 {
			if err := s.WriteFile(resource.Domain, file.ext, file.data); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *CertificatesStorage) filename(domain, extension string) (string, error) {
	safe, err := idna.ToASCII(strings.ReplaceAll(domain, "*", "_"))
	if err != nil || safe == "" || safe == "." || safe == ".." || strings.ContainsAny(safe, "/\\:") {
		return "", errors.New("invalid ACME certificate domain")
	}
	return filepath.Join(s.rootPath, safe+extension), nil
}

func (s *CertificatesStorage) ReadFile(domain, extension string) ([]byte, error) {
	path, err := s.filename(domain, extension)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
func (s *CertificatesStorage) ReadCertificate(domain string) (*x509.Certificate, error) {
	data, err := s.ReadFile(domain, ".crt")
	if err != nil {
		return nil, err
	}
	chain, err := certcrypto.ParsePEMBundle(data)
	if err != nil {
		return nil, err
	}
	if len(chain) == 0 || chain[0].IsCA {
		return nil, errors.New("ACME bundle must start with a leaf certificate")
	}
	return chain[0], nil
}
func (s *CertificatesStorage) WriteFile(domain, extension string, data []byte) error {
	path, err := s.filename(domain, extension)
	if err != nil {
		return err
	}
	return writePrivateFile(path, data)
}
