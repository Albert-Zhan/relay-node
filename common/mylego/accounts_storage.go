package mylego

import (
	"crypto"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-acme/lego/v4/certcrypto"
	"golang.org/x/crypto/acme"
)

// Preserve the existing accounts/<CA>/<email>/keys layout on upgrade.
type AccountsStorage struct {
	accountFilePath string
	keyPath         string
}

func NewAccountsStorage(l *LegoCMD) (*AccountsStorage, error) {
	email := l.C.Email
	if strings.ContainsAny(email, "/\\") || email == "." || email == ".." || strings.Contains(email, ":") {
		return nil, errors.New("invalid ACME account name")
	}
	u, err := url.Parse(acme.LetsEncryptURL)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(l.path, "accounts", strings.ReplaceAll(u.Host, ":", "_"), email)
	return &AccountsStorage{accountFilePath: filepath.Join(dir, "account.json"), keyPath: filepath.Join(dir, "keys", email+".key")}, nil
}

func (s *AccountsStorage) Save(account *Account) error {
	data, err := json.Marshal(account, jsontext.WithIndent("\t"), json.Deterministic(true))
	if err != nil {
		return err
	}
	return writePrivateFile(s.accountFilePath, data)
}

func (s *AccountsStorage) LoadAccount(privateKey crypto.PrivateKey) (*Account, error) {
	data, err := os.ReadFile(s.accountFilePath)
	if err != nil {
		return nil, err
	}
	var account Account
	if err := json.Unmarshal(data, &account); err != nil {
		return nil, errors.New("invalid ACME account metadata")
	}
	account.key = privateKey
	if account.Registration == nil || account.Registration.Body.Status == "" {
		client, err := newClient(&account)
		if err != nil {
			return nil, err
		}
		account.Registration, err = client.Registration.ResolveAccountByKey()
		if err != nil {
			return nil, fmt.Errorf("recover ACME account: %w", err)
		}
		if err = s.Save(&account); err != nil {
			return nil, err
		}
	}
	return &account, nil
}

func (s *AccountsStorage) account(email string) (*Account, error) {
	key, err := loadPrivateKey(s.keyPath)
	if errors.Is(err, os.ErrNotExist) {
		// Do not pair an existing registration with a newly generated key.
		if _, statErr := os.Stat(s.accountFilePath); statErr == nil {
			return nil, errors.New("ACME account key missing; restore the saved key")
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return nil, statErr
		}
		if err = os.MkdirAll(filepath.Dir(s.keyPath), 0700); err != nil {
			return nil, err
		}
		key, err = certcrypto.GeneratePrivateKey(certcrypto.EC256)
		if err != nil {
			return nil, err
		}
		if err = writePrivateFile(s.keyPath, pem.EncodeToMemory(certcrypto.PEMBlock(key))); err != nil {
			return nil, err
		}
	}
	if err != nil {
		return nil, fmt.Errorf("load ACME account key: %w", err)
	}
	account, err := s.LoadAccount(key)
	if errors.Is(err, os.ErrNotExist) {
		return &Account{Email: email, key: key}, nil
	}
	return account, err
}

func loadPrivateKey(file string) (crypto.PrivateKey, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("invalid ACME private key PEM")
	}
	switch block.Type {
	case "RSA PRIVATE KEY":
		return x509.ParsePKCS1PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		return x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, errors.New("unknown ACME private key type")
	}
}
