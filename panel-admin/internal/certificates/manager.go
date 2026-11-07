package certificates

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Manager struct {
	Store  *store.Store
	Issuer Issuer
}

func (m *Manager) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		m.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (m *Manager) Tick(ctx context.Context) {
	var due []store.Certificate
	if m.Store.DB.WithContext(ctx).Where("source = ? AND next_check_at <= ?", "dns", time.Now().UTC()).Order("next_check_at ASC").Limit(5).Find(&due).Error != nil {
		return
	}
	for _, p := range due {
		if ctx.Err() != nil {
			return
		}
		m.process(ctx, p.ID)
	}
}
func (m *Manager) process(ctx context.Context, id uint64) {
	// A dedicated connection retains the advisory lock throughout issuance. A
	// stopped worker releases it with a fresh context before returning the connection.
	_ = m.Store.DB.Connection(func(db *gorm.DB) error {
		db = db.Session(&gorm.Session{NewDB: true})
		var locked int
		name := fmt.Sprintf("panel-cert-%d", id)
		if db.WithContext(ctx).Raw("SELECT GET_LOCK(?, 0)", name).Scan(&locked).Error != nil || locked != 1 {
			return nil
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			db.WithContext(cleanup).Exec("SELECT RELEASE_LOCK(?)", name)
		}()
		var p store.Certificate
		if err := db.WithContext(ctx).First(&p, id).Error; err != nil {
			return err
		}
		defer func() {
			if recover() != nil {
				// Never include provider panic values: they may contain credentials.
				log.Printf("Certificate job interrupted: id=%d", p.ID)
				_ = m.failed(ctx, p, "证书任务异常，将自动重试")
			}
		}()
		if p.Source != "dns" || p.NextCheckAt.After(time.Now().UTC()) {
			return nil
		}
		jobCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		var domains []string
		var cfg Config
		secret, e := m.Store.Box.Open(p.ConfigCipher, "certificate.config.v1")
		if e != nil || json.Unmarshal(secret, &cfg) != nil || json.Unmarshal([]byte(p.Domains), &domains) != nil {
			return m.failed(ctx, p, "证书配置无法解密，请检查主密钥")
		}
		var account []byte
		if len(p.AccountCipher) > 0 {
			account, e = m.Store.Box.Open(p.AccountCipher, "certificate.account.v1")
			if e != nil {
				return m.failed(ctx, p, "ACME 账户无法解密")
			}
		}
		current, e := m.Material(ctx, p.ID, p.Revision)
		if e != nil {
			return m.failed(ctx, p, "证书存储不可用")
		}
		issuer := m.Issuer
		if issuer == nil {
			issuer = ACMEIssuer{}
		}
		result, e := issuer.Process(jobCtx, IssueRequest{Domains: domains, Provider: p.Provider, Config: cfg, Account: account, Current: current, RenewAt: p.RenewAt}, func(raw []byte) error {
			res := m.Store.DB.WithContext(jobCtx).Model(&store.Certificate{}).Where("id = ? AND config_version = ?", p.ID, p.ConfigVersion).Update("account_cipher", m.Store.Box.Seal(raw, "certificate.account.v1"))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return errors.New("certificate settings changed")
			}
			return nil
		})
		if e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Printf("Certificate job failed: id=%d", p.ID)
			return m.failed(ctx, p, "签发或续期失败，请检查 DNS 权限、域名和 CA 状态")
		}
		if result.Material != nil {
			if e = m.Publish(jobCtx, p.ID, p.ConfigVersion, *result.Material); e != nil {
				return m.failed(ctx, p, "证书发布失败，将继续使用原版本")
			}
		}
		return m.Store.DB.WithContext(ctx).Model(&store.Certificate{}).Where("id = ? AND config_version = ?", p.ID, p.ConfigVersion).Updates(map[string]any{"renew_at": result.RenewAt, "next_check_at": result.NextCheck, "failures": 0, "last_error": ""}).Error
	})
}
func (m *Manager) failed(ctx context.Context, p store.Certificate, message string) error {
	delay := time.Minute * time.Duration(1<<min(p.Failures, 9))
	return m.Store.DB.WithContext(ctx).Model(&store.Certificate{}).Where("id = ? AND config_version = ?", p.ID, p.ConfigVersion).Updates(map[string]any{"failures": gorm.Expr("failures + 1"), "last_error": message, "next_check_at": time.Now().UTC().Add(delay)}).Error
}
func (m *Manager) Material(ctx context.Context, id, revision uint64) (*Material, error) {
	if revision == 0 {
		return nil, nil
	}
	var v store.CertificateVersion
	if err := m.Store.DB.WithContext(ctx).First(&v, "certificate_id = ? AND revision = ?", id, revision).Error; err != nil {
		return nil, err
	}
	key, err := m.Store.Box.Open(v.KeyCipher, "certificate.key.v1")
	if err != nil {
		return nil, err
	}
	return &Material{Fullchain: v.Fullchain, PrivateKey: string(key)}, nil
}
func (m *Manager) Publish(ctx context.Context, id, configVersion uint64, material Material) error {
	return m.Store.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p store.Certificate
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, id).Error; err != nil {
			return err
		}
		if p.ConfigVersion != configVersion {
			return errors.New("certificate settings changed")
		}
		var domains []string
		if err := json.Unmarshal([]byte(p.Domains), &domains); err != nil {
			return err
		}
		now := time.Now().UTC()
		leaf, fp, err := Validate(material, domains, now)
		if err != nil {
			return err
		}
		if fp == p.Fingerprint {
			return nil
		}
		version := store.CertificateVersion{CertificateID: id, Revision: p.Revision + 1, Fullchain: material.Fullchain, KeyCipher: m.Store.Box.Seal([]byte(material.PrivateKey), "certificate.key.v1"), Fingerprint: fp, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, CreatedAt: now}
		if err = tx.Create(&version).Error; err != nil {
			return err
		}
		return tx.Model(&p).Updates(map[string]any{"revision": version.Revision, "fingerprint": fp, "not_before": leaf.NotBefore, "not_after": leaf.NotAfter, "renew_at": FallbackRenewAt(leaf), "last_error": "", "failures": 0}).Error
	})
}
