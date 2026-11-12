package main

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
)

const licenseQueryPageSize = 2

var (
	errCustomerEmail   = errors.New("provide a valid customer email (up to 254 bytes)")
	errCustomerRemark  = errors.New("remark must be a single line of up to 300 characters")
	licenseViewColumns = []string{"id", "panel_ips", "expires_at", "revoked", "email", "remark"}
)

type licenseCustomer struct {
	Email  string
	Remark string
}

func (c *licenseCustomer) normalize() error {
	if c.Email != "" {
		email, err := normalizeCustomerEmail(c.Email)
		if err != nil {
			return err
		}
		c.Email = email
	}
	c.Remark = strings.TrimSpace(c.Remark)
	if !utf8.ValidString(c.Remark) || utf8.RuneCountInString(c.Remark) > 300 || strings.ContainsFunc(c.Remark, unicode.IsControl) {
		return errCustomerRemark
	}
	return nil
}

func normalizeCustomerEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 254 {
		return "", errCustomerEmail
	}
	return value, nil
}

func (s *licenses) licenseByID(ctx context.Context, id string) (licenseRecord, error) {
	var record licenseRecord
	err := s.db.WithContext(ctx).Select(licenseViewColumns).Where("id = ?", id).Take(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return record, errLicenseNotFound
	}
	return record, err
}

func (s *licenses) licensesByEmail(ctx context.Context, email, afterID string) ([]licenseRecord, error) {
	var records []licenseRecord
	err := s.db.WithContext(ctx).Select(licenseViewColumns).Where("email = ? AND id > ?", email, afterID).
		Order("id").Limit(licenseQueryPageSize + 1).Find(&records).Error
	return records, err
}

// A replayed Telegram renewal must never shorten an existing license.
func (s *licenses) extend(ctx context.Context, id string, expiry time.Time) error {
	return s.change(ctx, id, map[string]any{"expires_at": gorm.Expr("GREATEST(expires_at, ?)", expiry.Unix())}, false)
}
