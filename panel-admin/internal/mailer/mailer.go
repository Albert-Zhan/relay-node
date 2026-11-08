// Package mailer delivers transactional account codes over authenticated TLS.
package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
)

type Sender interface {
	Send(context.Context, string, string, string) error
}
type SMTP struct {
	Config    config.Mail
	tlsConfig *tls.Config
}

func (s SMTP) Send(ctx context.Context, to, subject, body string) error {
	c := s.Config
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		return errors.New("invalid mail sender")
	}
	target, err := mail.ParseAddress(to)
	if err != nil || strings.ContainsAny(to+subject, "\r\n") {
		return errors.New("invalid mail recipient")
	}
	host, _, err := net.SplitHostPort(c.Address)
	if err != nil {
		return err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	var conn net.Conn
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if s.tlsConfig != nil {
		tlsConfig = s.tlsConfig.Clone()
		tlsConfig.ServerName = host
		tlsConfig.MinVersion = tls.VersionTLS12
	}
	if c.TLS == "tls" {
		conn, err = (&tls.Dialer{NetDialer: &dialer, Config: tlsConfig}).DialContext(ctx, "tcp", c.Address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", c.Address)
	}
	if err != nil {
		return errors.New("SMTP connection failed")
	}
	defer conn.Close()
	deadline := time.Now().Add(10 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return errors.New("SMTP greeting failed")
	}
	defer client.Close()
	if c.TLS != "tls" {
		if err = client.StartTLS(tlsConfig); err != nil {
			return errors.New("SMTP requires STARTTLS")
		}
	}
	if c.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", c.Username, c.Password, host)); err != nil {
			return errors.New("SMTP authentication failed")
		}
	}
	if err = client.Mail(from.Address); err != nil {
		return errors.New("SMTP sender rejected")
	}
	if err = client.Rcpt(target.Address); err != nil {
		return errors.New("SMTP recipient rejected")
	}
	w, err := client.Data()
	if err != nil {
		return errors.New("SMTP data rejected")
	}
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", from.String(), target.String(), mime.QEncoding.Encode("UTF-8", subject), strings.ReplaceAll(body, "\n", "\r\n"))
	if _, err = w.Write([]byte(message)); err != nil {
		return errors.New("SMTP write failed")
	}
	if err = w.Close(); err != nil {
		return errors.New("SMTP delivery failed")
	}
	return nil
}
