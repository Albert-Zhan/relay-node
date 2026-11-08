package mailer

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
)

func TestSMTPVerifiedTLSDelivery(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	for _, mode := range []string{"tls", "starttls"} {
		t.Run(mode, func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			received := make(chan string, 1)
			go func() {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				serverTLS := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
				encrypted := mode == "tls"
				if encrypted {
					conn = tls.Server(conn, serverTLS)
				}
				p := textproto.NewConn(conn)
				p.PrintfLine("220 localhost ESMTP")
				for {
					line, err := p.ReadLine()
					if err != nil {
						return
					}
					switch {
					case strings.HasPrefix(line, "EHLO"):
						if encrypted {
							p.PrintfLine("250-localhost\r\n250 AUTH PLAIN")
						} else {
							p.PrintfLine("250-localhost\r\n250 STARTTLS")
						}
					case line == "STARTTLS":
						p.PrintfLine("220 ready")
						conn = tls.Server(conn, serverTLS)
						p = textproto.NewConn(conn)
						encrypted = true
					case strings.HasPrefix(line, "AUTH PLAIN "):
						if !encrypted {
							return
						}
						p.PrintfLine("235 authenticated")
					case strings.HasPrefix(line, "MAIL FROM:"), strings.HasPrefix(line, "RCPT TO:"):
						p.PrintfLine("250 ok")
					case line == "DATA":
						p.PrintfLine("354 send message")
						body, err := p.ReadDotBytes()
						if err != nil {
							return
						}
						received <- string(body)
						p.PrintfLine("250 queued")
					default:
						return
					}
				}
			}()
			sender := SMTP{Config: config.Mail{Address: listener.Addr().String(), From: "Panel <panel@example.com>", Username: "test-user", Password: "test-password", TLS: mode}, tlsConfig: &tls.Config{RootCAs: roots}}
			if err := sender.Send(context.Background(), "user@example.com", "验证码", "测试验证码：12345678"); err != nil {
				t.Fatal(err)
			}
			select {
			case body := <-received:
				if !strings.Contains(body, "12345678") || !strings.Contains(body, "charset=UTF-8") {
					t.Fatal("mail content missing")
				}
			case <-time.After(time.Second):
				t.Fatal("message not delivered")
			}
		})
	}
}
func TestSMTPRefusesPlaintextDowngrade(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second))
		p := textproto.NewConn(conn)
		p.PrintfLine("220 localhost")
		p.ReadLine()
		p.PrintfLine("250 localhost")
		line, _ := p.ReadLine()
		if line == "STARTTLS" {
			p.PrintfLine("500 not supported")
		}
	}()
	err = (SMTP{Config: config.Mail{Address: l.Addr().String(), From: "panel@example.com", Username: "user", Password: "secret", TLS: "starttls"}}).Send(context.Background(), "user@example.com", "code", "12345678")
	if err == nil {
		t.Fatal("SMTP downgraded to plaintext")
	}
}
