// Package certificates manages panel-owned certificate issuance and renewal.
package certificates

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net"
	"slices"
	"strings"
	"time"
)

type Config struct {
	Email       string            `json:"email"`
	Staging     bool              `json:"staging"`
	Credentials map[string]string `json:"credentials"`
}

type Material struct {
	Fullchain  string `json:"fullchain"`
	PrivateKey string `json:"private_key"`
}

func Domains(input []string) ([]string, error) {
	if len(input) == 0 || len(input) > 20 {
		return nil, errors.New("证书需要 1–20 个域名")
	}
	out := make([]string, 0, len(input))
	for _, v := range input {
		v = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(v), "."))
		host := strings.TrimPrefix(v, "*.")
		if len(v) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
			return nil, errors.New("证书域名必须是完整 DNS 域名，可使用 *.example.com")
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return nil, errors.New("证书域名无效")
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					return nil, errors.New("证书域名需使用 ASCII / Punycode")
				}
			}
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
func Covers(domains []string, host string) bool {
	cert := &x509.Certificate{DNSNames: domains}
	return cert.VerifyHostname(host) == nil
}
func Validate(m Material, domains []string, now time.Time) (*x509.Certificate, string, error) {
	if len(m.Fullchain) > 128<<10 || len(m.PrivateKey) > 32<<10 {
		return nil, "", errors.New("证书或私钥过大")
	}
	pair, err := tls.X509KeyPair([]byte(m.Fullchain), []byte(m.PrivateKey))
	if err != nil || len(pair.Certificate) == 0 {
		return nil, "", errors.New("证书和私钥不匹配或 PEM 格式错误")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || leaf.IsCA || now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return nil, "", errors.New("证书尚未生效、已经过期或不是服务器证书")
	}
	if len(leaf.ExtKeyUsage) > 0 {
		server := false
		for _, usage := range leaf.ExtKeyUsage {
			if usage == x509.ExtKeyUsageAny || usage == x509.ExtKeyUsageServerAuth {
				server = true
			}
		}
		if !server {
			return nil, "", errors.New("证书用途不包含 TLS 服务器认证")
		}
	}
	for _, name := range domains {
		if strings.HasPrefix(name, "*.") {
			if !slices.Contains(leaf.DNSNames, name) {
				return nil, "", errors.New("证书未覆盖指定通配符域名")
			}
		} else if leaf.VerifyHostname(name) != nil {
			return nil, "", errors.New("证书未覆盖指定域名")
		}
	}
	for i := 1; i < len(pair.Certificate); i++ {
		child, e := x509.ParseCertificate(pair.Certificate[i-1])
		if e != nil {
			return nil, "", errors.New("证书链无效")
		}
		issuer, e := x509.ParseCertificate(pair.Certificate[i])
		if e != nil || child.CheckSignatureFrom(issuer) != nil {
			return nil, "", errors.New("证书链顺序或签名无效")
		}
	}
	sum := sha256.Sum256(leaf.Raw)
	return leaf, hex.EncodeToString(sum[:]), nil
}
func KeyPEM(key any) (string, error) {
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})), nil
}
func FallbackRenewAt(cert *x509.Certificate) time.Time {
	lifetime := cert.NotAfter.Sub(cert.NotBefore)
	remaining := lifetime / 3
	if lifetime < 10*24*time.Hour {
		remaining = lifetime / 2
	}
	return cert.NotAfter.Add(-remaining)
}
