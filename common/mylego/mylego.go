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

// Contain unexpected provider panics at the integration boundary. Local
// account, challenge and certificate operations return ordinary errors.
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
	dnsEnvMu.Lock()
	defer dnsEnvMu.Unlock()
	return l.obtainIfMissing()
}

func (l *LegoCMD) obtainIfMissing() (string, string, error) {
	cert, key, err := checkCertFile(l.path, l.C.CertDomain)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return cert, key, err
	}
	if err := l.obtain([]string{l.C.CertDomain}, false); err != nil {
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
	renewed, err = l.renew()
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
	cert, err := storage.filename(domain, ".crt")
	if err != nil {
		return "", "", err
	}
	key, err := storage.filename(domain, ".key")
	if err != nil {
		return "", "", err
	}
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
