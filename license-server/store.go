package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const codePrefix = "rn_"

type licenses struct{ db *sql.DB }

func openLicenses(path string) (*licenses, error) {
	if path == "" {
		return nil, errors.New("database path is required")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// The file is created privately before SQLite opens it. Existing files
	// retain their permissions and must be in an operator-controlled directory.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_pragma=busy_timeout%3D5000"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, statement := range []string{
		"PRAGMA journal_mode = WAL",
		`CREATE TABLE IF NOT EXISTS licenses (
		  id TEXT PRIMARY KEY,
		  code_hash TEXT NOT NULL UNIQUE,
		  expires_at INTEGER NOT NULL,
		  revoked INTEGER NOT NULL DEFAULT 0
		) STRICT`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &licenses{db: db}, nil
}

func codeHash(code string) string {
	hash := sha256.Sum256([]byte(code))
	return hex.EncodeToString(hash[:])
}

func (s *licenses) issue(ctx context.Context, expiry time.Time) (id, code string, err error) {
	var secret [32]byte
	rand.Read(secret[:])
	code = codePrefix + base64.RawURLEncoding.EncodeToString(secret[:])
	var publicID [16]byte
	rand.Read(publicID[:])
	id = base64.RawURLEncoding.EncodeToString(publicID[:])
	_, err = s.db.ExecContext(ctx, "INSERT INTO licenses (id, code_hash, expires_at) VALUES (?, ?, ?)", id, codeHash(code), expiry.Unix())
	return id, code, err
}

func (s *licenses) update(ctx context.Context, id string, expiry time.Time, revoke bool) error {
	var result sql.Result
	var err error
	if revoke {
		result, err = s.db.ExecContext(ctx, "UPDATE licenses SET revoked = 1 WHERE id = ?", id)
	} else {
		result, err = s.db.ExecContext(ctx, "UPDATE licenses SET expires_at = ? WHERE id = ? AND revoked = 0", expiry.Unix(), id)
	}
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.New("license ID is unknown or already revoked")
	}
	return nil
}

func (s *licenses) lookup(ctx context.Context, hash string) (expiry time.Time, status string, err error) {
	var unix int64
	var revoked bool
	err = s.db.QueryRowContext(ctx, "SELECT expires_at, revoked FROM licenses WHERE code_hash = ?", hash).Scan(&unix, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, "invalid", nil
	}
	if err != nil {
		return time.Time{}, "", err
	}
	if revoked {
		return time.Time{}, "revoked", nil
	}
	return time.Unix(unix, 0).UTC(), "active", nil
}
