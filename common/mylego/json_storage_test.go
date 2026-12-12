package mylego

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-acme/lego/v4/certificate"
)

func TestExistingAccountJSONSurvivesV2RoundTrip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "account.json")
	const existing = `{"email":"admin@example.test","registration":{"body":{"status":"valid","contact":["mailto:admin@example.test"]},"uri":"https://ca.example.test/account/1"}}`
	if err := os.WriteFile(file, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	storage := &AccountsStorage{accountFilePath: file}
	account, err := storage.LoadAccount(nil)
	if err != nil {
		t.Fatal(err)
	}
	if account.Email != "admin@example.test" || account.Registration.URI != "https://ca.example.test/account/1" || account.Registration.Body.Status != "valid" {
		t.Fatal("existing registration metadata changed")
	}
	if err := storage.Save(account); err != nil {
		t.Fatal(err)
	}
	if next, err := storage.LoadAccount(nil); err != nil || next.Registration.URI != account.Registration.URI || next.Email != account.Email {
		t.Fatal("registration metadata lost on save")
	}
}

func TestExistingCertificateJSONSurvivesV2RoundTrip(t *testing.T) {
	storage := NewCertificatesStorage(t.TempDir())
	if err := storage.CreateRootFolder(); err != nil {
		t.Fatal(err)
	}
	const domain = "node.example.test"
	const existing = `{"domain":"node.example.test","certUrl":"https://ca.example.test/cert/1","certStableUrl":"https://ca.example.test/stable/1"}`
	if err := storage.WriteFile(domain, ".json", []byte(existing)); err != nil {
		t.Fatal(err)
	}
	read := func() certificate.Resource {
		t.Helper()
		data, err := storage.ReadFile(domain, ".json")
		if err != nil {
			t.Fatal(err)
		}
		var resource certificate.Resource
		if err = json.Unmarshal(data, &resource); err != nil {
			t.Fatal(err)
		}
		return resource
	}
	resource := read()
	if resource.Domain != domain || resource.CertURL != "https://ca.example.test/cert/1" || resource.CertStableURL != "https://ca.example.test/stable/1" {
		t.Fatal("existing certificate metadata changed")
	}
	resource.Certificate = []byte("test certificate bytes")
	resource.PrivateKey = []byte("test private key bytes")
	if err := storage.SaveResource(&resource); err != nil {
		t.Fatal(err)
	}
	raw, err := storage.ReadFile(domain, ".json")
	if err != nil {
		t.Fatal(err)
	}
	var metadata map[string]any
	if json.Unmarshal(raw, &metadata) != nil || len(metadata) != 3 {
		t.Fatal("metadata schema changed or included certificate/key material")
	}
	if next := read(); next.CertURL != resource.CertURL || next.CertStableURL != resource.CertStableURL {
		t.Fatal("certificate metadata lost on save")
	}
}
