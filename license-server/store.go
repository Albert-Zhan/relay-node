package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"golang.org/x/sync/singleflight"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const codePrefix = "rn_"

var (
	errCacheInvalidation = errors.New("could not invalidate the Redis license cache; the change was rolled back")
	errLicenseNotFound   = errors.New("license ID is unknown")
	errLicenseRevoked    = errors.New("license is already revoked")
	errLicenseExists     = errors.New("license already issued")
)

type licenseRecord struct {
	ID        string `gorm:"type:varchar(22) CHARACTER SET ascii COLLATE ascii_bin;primaryKey"`
	CodeHash  string `gorm:"type:char(64) CHARACTER SET ascii COLLATE ascii_bin;not null;uniqueIndex"`
	ExpiresAt int64  `gorm:"not null"`
	Revoked   bool   `gorm:"not null;default:false"`
	PanelIPs  string `gorm:"type:varchar(768) CHARACTER SET ascii COLLATE ascii_bin;not null;default:''"`
	Email     string `gorm:"type:varchar(254) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin;not null;default:'';index"`
	Remark    string `gorm:"type:varchar(300) CHARACTER SET utf8mb4;not null;default:''"`
}

func (licenseRecord) TableName() string { return "licenses" }

type licenseState struct {
	ExpiresAt int64  `json:"expires_at"`
	Revoked   bool   `json:"revoked"`
	PanelIPs  string `json:"panel_ips"`
}

type licenses struct {
	db    *gorm.DB
	cache *licenseCache
	loads singleflight.Group
}

func openLicenses(dsn, redisURL, prefix string) (*licenses, error) {
	cfg, err := mysqldriver.ParseDSN(dsn)
	if err != nil || dsn == "" || cfg.DBName == "" {
		return nil, errors.New("set RELAY_LICENSE_MYSQL_DSN to a MySQL DSN with a database name")
	}
	cfg.Timeout = 3 * time.Second
	cfg.ReadTimeout = 3 * time.Second
	cfg.WriteTimeout = 3 * time.Second
	db, err := gorm.Open(mysql.Open(cfg.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("connect to license MySQL database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(3 * time.Minute)
	cache, err := newLicenseCache(redisURL, prefix)
	if err != nil {
		sqlDB.Close()
		return nil, err
	}
	return &licenses{db: db, cache: cache}, nil
}

func (s *licenses) close() {
	if s.cache != nil {
		s.cache.redis.Close()
	}
	if db, err := s.db.DB(); err == nil {
		db.Close()
	}
}

func (s *licenses) migrate(ctx context.Context) error {
	return s.db.WithContext(ctx).Set("gorm:table_options", "ENGINE=InnoDB").AutoMigrate(&licenseRecord{})
}

func codeHash(code string) string {
	hash := sha256.Sum256([]byte(code))
	return hex.EncodeToString(hash[:])
}

func (s *licenses) issue(ctx context.Context, expiry time.Time, panelIPs []netip.Addr, customer licenseCustomer) (id, code string, err error) {
	var publicID [16]byte
	rand.Read(publicID[:])
	id = base64.RawURLEncoding.EncodeToString(publicID[:])
	code, err = s.issueWithID(ctx, id, expiry, panelIPs, customer)
	return id, code, err
}

func (s *licenses) issueWithID(ctx context.Context, id string, expiry time.Time, panelIPs []netip.Addr, customer licenseCustomer) (string, error) {
	bound, err := encodePanelIPs(panelIPs)
	if err != nil {
		return "", err
	}
	if err := customer.normalize(); err != nil {
		return "", err
	}
	var secret [32]byte
	rand.Read(secret[:])
	code := codePrefix + base64.RawURLEncoding.EncodeToString(secret[:])
	row := licenseRecord{
		ID: id, CodeHash: codeHash(code), ExpiresAt: expiry.Unix(), PanelIPs: bound,
		Email: customer.Email, Remark: customer.Remark,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		var duplicate *mysqldriver.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return "", errLicenseExists
		}
		return "", err
	}
	return code, nil
}

func (s *licenses) update(ctx context.Context, id string, expiry time.Time, revoke bool) error {
	if revoke {
		return s.change(ctx, id, map[string]any{"revoked": true}, true)
	}
	return s.change(ctx, id, map[string]any{"expires_at": expiry.Unix()}, false)
}

func (s *licenses) bind(ctx context.Context, id string, panelIPs []netip.Addr) error {
	bound, err := encodePanelIPs(panelIPs)
	if err != nil {
		return err
	}
	return s.change(ctx, id, map[string]any{"panel_ips": bound}, false)
}

func (s *licenses) change(ctx context.Context, id string, updates map[string]any, allowRevoked bool) error {
	if s.cache == nil {
		return errors.New("set RELAY_LICENSE_REDIS_URL before changing a license")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row licenseRecord
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errLicenseNotFound
		}
		if err != nil {
			return err
		}
		if row.Revoked && !allowRevoked {
			return errLicenseRevoked
		}
		if err := tx.Model(&row).Updates(updates).Error; err != nil {
			return err
		}
		// A successful write always clears the shared cache. Cache misses that
		// could refill it take a shared lock and see the committed state.
		return s.cache.invalidate(ctx, row.CodeHash)
	})
}

func readLicenseState(db *gorm.DB, hash string) (licenseState, error) {
	var state licenseState
	err := db.Model(&licenseRecord{}).Select("expires_at", "revoked", "panel_ips").Where("code_hash = ?", hash).Take(&state).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return licenseState{}, nil
	}
	return state, err
}

func (s *licenses) lookup(ctx context.Context, hash string, requested []netip.Addr) (time.Time, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	state, err := s.loadState(ctx, hash)
	if err != nil {
		return time.Time{}, "", err
	}
	if state.Revoked {
		return time.Time{}, "revoked", nil
	}
	if state.ExpiresAt == 0 {
		return time.Time{}, "invalid", nil
	}
	if state.PanelIPs == "" {
		return time.Time{}, "panel_unbound", nil
	}
	if !matchPanelIPs(state.PanelIPs, requested) {
		return time.Time{}, "panel_ip_mismatch", nil
	}
	return time.Unix(state.ExpiresAt, 0).UTC(), "active", nil
}

func (s *licenses) loadState(ctx context.Context, hash string) (licenseState, error) {
	if s.cache == nil {
		return readLicenseState(s.db.WithContext(ctx), hash)
	}
	state, err := s.cache.get(ctx, hash)
	if err != nil {
		return readLicenseState(s.db.WithContext(ctx), hash)
	}
	if state.ExpiresAt != 0 {
		return state, nil
	}
	// Group simultaneous cache misses for the same license. The query has
	// its own timeout so cancelling one HTTP request doesn't fail the others.
	result := s.loads.DoChan(hash, func() (any, error) {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		db := s.db.WithContext(loadCtx)
		state, err := s.cache.get(loadCtx, hash)
		if err != nil {
			return readLicenseState(db, hash)
		}
		if state.ExpiresAt != 0 {
			return state, nil
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			var err error
			state, err = readLicenseState(tx.Clauses(clause.Locking{Strength: "SHARE"}), hash)
			if err == nil && state.ExpiresAt != 0 {
				s.cache.fill(loadCtx, hash, state)
			}
			return err
		})
		return state, err
	})
	select {
	case <-ctx.Done():
		return licenseState{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return licenseState{}, r.Err
		}
		state := r.Val.(licenseState)
		if !r.Shared || state.ExpiresAt == 0 {
			return state, nil
		}
		// A caller may join just after a mutation invalidated the state read
		// by the group. Recheck the shared cache before using that result.
		if current, _ := s.cache.get(ctx, hash); current.ExpiresAt != 0 {
			return current, nil
		}
		return readLicenseState(s.db.WithContext(ctx), hash)
	}
}
