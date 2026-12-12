package mylego

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func New(certConf *CertConfig) (*LegoCMD, error) {
	if certConf == nil {
		return nil, errors.New("certificate configuration is required")
	}
	// Set default path to configPath/cert
	var p = ""
	configPath := os.Getenv("XRAY_LOCATION_CONFIG")
	if configPath != "" {
		p = configPath
	} else if cwd, err := os.Getwd(); err == nil {
		p = cwd
	} else {
		p = "."
	}

	defaultPath := filepath.Join(p, "cert")
	lego := &LegoCMD{
		C:    certConf,
		path: defaultPath,
	}

	return lego, nil
}

// The underlying lego helpers panic on errors. Convert them at the public
// boundary so one failed issuance does not terminate the node.
func recoverLego(err *error) {
	if r := recover(); r != nil {
		switch x := r.(type) {
		case string:
			*err = errors.New(x)
		case error:
			*err = x
		default:
			*err = errors.New("unknown certificate error")
		}
	}
}

func (l *LegoCMD) DNSCert() (certPath, keyPath string, err error) {
	defer recoverLego(&err)
	cleanup, err := l.setDNSEnv()
	if err != nil {
		return "", "", err
	}
	defer cleanup()
	return l.obtainIfMissing()
}

func (l *LegoCMD) HTTPCert() (certPath, keyPath string, err error) {
	defer recoverLego(&err)
	return l.obtainIfMissing()
}

func (l *LegoCMD) obtainIfMissing() (string, string, error) {
	cert, key, err := checkCertFile(l.path, l.C.CertDomain)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return cert, key, err
	}
	if err := l.Run(); err != nil {
		return "", "", err
	}
	return checkCertFile(l.path, l.C.CertDomain)
}

func (l *LegoCMD) RenewCert() (certPath, keyPath string, renewed bool, err error) {
	defer recoverLego(&err)
	cleanup, err := l.setDNSEnv()
	if err != nil {
		return "", "", false, err
	}
	defer cleanup()
	renewed, err = l.Renew()
	if err != nil {
		return "", "", false, err
	}
	certPath, keyPath, err = checkCertFile(l.path, l.C.CertDomain)
	return
}

func checkCertFile(defaultPath, domain string) (string, string, error) {
	root, err := filepath.Abs(defaultPath)
	if err != nil {
		return "", "", err
	}
	storage := NewCertificatesStorage(root)
	cert := storage.GetFileName(domain, ".crt")
	key := storage.GetFileName(domain, ".key")
	var missing error
	for _, file := range []string{cert, key} {
		info, err := os.Stat(file)
		if errors.Is(err, os.ErrNotExist) {
			missing = err
			continue
		}
		if err != nil {
			return "", "", err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return "", "", fmt.Errorf("invalid certificate file %q", file)
		}
	}
	if missing != nil {
		return "", "", missing
	}
	return cert, key, nil
}

var dnsEnvMu sync.Mutex

// lego's provider factory reads process environment. Serialize provider use and
// restore each variable so credentials cannot bleed into another node.
func (l *LegoCMD) setDNSEnv() (func(), error) {
	dnsEnvMu.Lock()
	type previous struct {
		value  string
		exists bool
	}
	old := make(map[string]previous)
	cleanup := func() {
		for key, v := range old {
			if v.exists {
				os.Setenv(key, v.value)
			} else {
				os.Unsetenv(key)
			}
		}
		dnsEnvMu.Unlock()
	}
	for name, value := range l.C.DNSEnv {
		key := strings.ToUpper(name)
		if _, duplicate := old[key]; duplicate {
			cleanup()
			return nil, errors.New("duplicate DNS environment key after case normalization")
		}
		prev, exists := os.LookupEnv(key)
		old[key] = previous{prev, exists}
		if err := os.Setenv(key, value); err != nil {
			cleanup()
			return nil, err
		}
	}
	return cleanup, nil
}
