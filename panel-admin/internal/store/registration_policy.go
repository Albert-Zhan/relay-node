package store

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"golang.org/x/net/idna"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RegistrationPolicy struct {
	ID             uint64    `gorm:"primaryKey" json:"-"`
	CaptchaEnabled bool      `json:"captcha_enabled"`
	DomainMode     string    `json:"domain_mode"`
	DomainsJSON    string    `gorm:"column:domains" json:"-"`
	Domains        []string  `gorm:"-" json:"domains"`
	Version        int64     `json:"version"`
	UpdatedAt      time.Time `json:"updated_at"`
}
type RegistrationEvidence struct {
	PolicyVersion   int64
	CaptchaVerified bool
}

var ErrRegistrationPolicy = errors.New("注册策略已变化或验证未完成，请刷新并重新验证")

func RegistrationPolicyTx(tx *gorm.DB, lock bool) (RegistrationPolicy, error) {
	var p RegistrationPolicy
	if lock {
		tx = tx.Clauses(clause.Locking{Strength: "SHARE"})
	}
	err := tx.First(&p, 1).Error
	if err == nil {
		err = json.Unmarshal([]byte(p.DomainsJSON), &p.Domains)
	}
	return p, err
}
func (s *Store) RegistrationPolicy(ctx context.Context) (RegistrationPolicy, error) {
	return RegistrationPolicyTx(s.DB.WithContext(ctx), false)
}
func Domain(value string) (string, error) {
	v, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(value)), "."))
	if err != nil || v == "" || len(v) > 253 || strings.ContainsAny(v, "*@:/\\ \t\r\n") {
		return "", commerceError("邮箱域名格式不正确，请填写 example.com")
	}
	for _, label := range strings.Split(v, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", commerceError("邮箱域名格式不正确")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", commerceError("邮箱域名格式不正确")
			}
		}
	}
	return v, nil
}
func (p RegistrationPolicy) Allows(email string) bool {
	if p.DomainMode == "off" {
		return true
	}
	at := strings.LastIndexByte(email, '@')
	if at < 0 {
		return false
	}
	domain, err := Domain(email[at+1:])
	if err != nil {
		return false
	}
	matched := false
	for _, rule := range p.Domains {
		if domain == rule || strings.HasSuffix(domain, "."+rule) {
			matched = true
			break
		}
	}
	if p.DomainMode == "allow" {
		return matched
	}
	return !matched
}
func (s *Store) SaveRegistrationPolicy(ctx context.Context, p RegistrationPolicy, actor uint64, ip string) error {
	if p.DomainMode != "off" && p.DomainMode != "allow" && p.DomainMode != "deny" || len(p.Domains) > 200 {
		return commerceError("请选择有效的域名过滤模式，域名最多 200 项")
	}
	seen := map[string]bool{}
	domains := []string{}
	for _, v := range p.Domains {
		v, err := Domain(v)
		if err != nil {
			return err
		}
		if !seen[v] {
			seen[v] = true
			domains = append(domains, v)
		}
	}
	if p.DomainMode == "allow" && len(domains) == 0 {
		return commerceError("白名单模式至少填写一个域名")
	}
	p.Domains = domains
	raw, _ := json.Marshal(domains)
	p.DomainsJSON = string(raw)
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var old RegistrationPolicy
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&old, 1).Error; err != nil {
			return err
		}
		if old.Version != p.Version {
			return commerceError("注册设置已更新，请刷新后重试")
		}
		p.ID = 1
		p.Version++
		p.UpdatedAt = time.Now().UTC()
		if err := tx.Save(&p).Error; err != nil {
			return err
		}
		return AuditTx(tx, actor, "registration.policy", "policy", ip)
	})
}
