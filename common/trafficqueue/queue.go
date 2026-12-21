//go:build unix || (windows && windowsdev)

// Package trafficqueue stores immutable, bounded traffic batches on the node.
package trafficqueue

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/Albert-Zhan/relay-node/api"
	_ "modernc.org/sqlite"
)

var ErrFull = errors.New("traffic queue capacity reached")

type Queue struct {
	nodes      atomic.Int64
	db         *sql.DB
	lock       *os.File
	limit      int64
	auditLimit int64
}
type Batch struct {
	ID, Mode  string
	Rows      []api.UserTraffic
	CreatedAt time.Time
}
type Stats struct {
	Batches, Bytes, StorageBytes int64
	Oldest                       *time.Time
}

func Open(directory string, limit int64, auditLimits ...int64) (*Queue, error) {
	auditLimit := int64(64 << 20)
	if len(auditLimits) > 0 {
		auditLimit = auditLimits[0]
	}
	if limit <= 0 || auditLimit <= 0 {
		return nil, errors.New("invalid queue limit")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(directory, "traffic.lock")
	lock, err := openStateFile(lockPath)
	if err != nil {
		return nil, err
	}
	if err = lockStateFile(lock); err != nil {
		lock.Close()
		return nil, errors.New("traffic state directory already in use")
	}
	fail := func(err error) (*Queue, error) { closeStateLock(lock); return nil, err }
	path := filepath.Join(directory, "traffic.db")
	dbFile, err := openStateFile(path)
	if err != nil {
		return fail(err)
	}
	dbFile.Close()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fail(errors.New("traffic database must be a regular file"))
	}
	if err = os.Chmod(path, 0600); err != nil {
		return fail(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return fail(err)
	}
	db.SetMaxOpenConns(1)
	q := &Queue{db: db, lock: lock, limit: limit, auditLimit: auditLimit}
	var format int
	if err = db.QueryRow("PRAGMA user_version").Scan(&format); err != nil || format < 0 || format > 2 {
		q.Close()
		return nil, errors.New("unsupported traffic database format")
	}

	for _, statement := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA wal_autocheckpoint=256", "PRAGMA journal_size_limit=8388608", pageLimit(limit, auditLimit)} {
		if _, err = db.Exec(statement); err != nil {
			q.Close()
			return nil, err
		}
	}
	tx, err := db.Begin()
	if err != nil {
		q.Close()
		return nil, err
	}
	for _, statement := range []string{
		"CREATE TABLE IF NOT EXISTS batches (seq INTEGER PRIMARY KEY AUTOINCREMENT, identity TEXT NOT NULL, batch_id TEXT NOT NULL UNIQUE, mode TEXT NOT NULL, payload BLOB NOT NULL, bytes INTEGER NOT NULL, traffic_bytes INTEGER NOT NULL, created_at INTEGER NOT NULL)",
		"CREATE INDEX IF NOT EXISTS idx_batches_identity ON batches(identity,seq)",
		"CREATE TABLE IF NOT EXISTS audit_events(seq INTEGER PRIMARY KEY AUTOINCREMENT,identity TEXT NOT NULL,event_id TEXT NOT NULL,payload BLOB NOT NULL,bytes INTEGER NOT NULL,hits INTEGER NOT NULL,created_at INTEGER NOT NULL,UNIQUE(identity,event_id))",
		"CREATE INDEX IF NOT EXISTS idx_audit_events_identity ON audit_events(identity,seq)",
		"CREATE TABLE IF NOT EXISTS audit_metrics(identity TEXT PRIMARY KEY,dropped INTEGER NOT NULL DEFAULT 0,last_success INTEGER NOT NULL DEFAULT 0,last_error TEXT NOT NULL DEFAULT '')",
		"PRAGMA user_version=2"} {
		if _, err = tx.Exec(statement); err != nil {
			tx.Rollback()
			q.Close()
			return nil, err
		}
	}
	if err = initUsage(tx); err != nil {
		tx.Rollback()
		q.Close()
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		q.Close()
		return nil, err
	}

	var result string
	if err = db.QueryRow("PRAGMA quick_check").Scan(&result); err != nil || result != "ok" {
		q.Close()
		return nil, errors.New("traffic database integrity check failed")
	}
	return q, nil
}
func (q *Queue) Close() error {
	err := q.db.Close()
	closeStateLock(q.lock)
	return err
}
func (q *Queue) Enqueue(identity, mode string, rows []api.UserTraffic) error {
	if identity == "" || (mode != "v1" && mode != "v1-timed") || len(rows) == 0 || len(rows) > 500 {
		return errors.New("invalid traffic batch")
	}
	var up, down int64
	for _, r := range rows {
		if r.UID <= 0 || r.Upload < 0 || r.Download < 0 || r.Upload > 1<<40 || r.Download > 1<<40 {
			return errors.New("invalid traffic row")
		}
		up += r.Upload
		down += r.Download
		if up > 1<<40 || down > 1<<40 {
			return errors.New("traffic batch too large")
		}
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = q.reserve(tx, "traffic", identity, 1, int64(len(payload)), q.limit); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO batches(identity,batch_id,mode,payload,bytes,traffic_bytes,created_at) VALUES(?,?,?,?,?,?,?)", identity, uuid.NewV4().String(), mode, payload, len(payload), up+down, time.Now().Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (q *Queue) Peek(identity string) (*Batch, error) {
	var b Batch
	var raw []byte
	var stamp int64
	err := q.db.QueryRow("SELECT batch_id,mode,payload,created_at FROM batches WHERE identity=? ORDER BY seq LIMIT 1", identity).Scan(&b.ID, &b.Mode, &raw, &stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &b.Rows); err != nil {
		return nil, errors.New("invalid persisted traffic batch")
	}
	b.CreatedAt = time.Unix(stamp, 0).UTC()
	// Existing databases can contain pre-v1 rows. They retain their persisted batch ID.
	if b.Mode != "legacy" && b.Mode != "v1" && b.Mode != "v1-timed" {
		return nil, errors.New("unsupported persisted traffic mode")
	}
	return &b, nil
}
func (q *Queue) Ack(identity, id string) error {
	result, err := q.db.Exec("DELETE FROM batches WHERE identity=? AND batch_id=?", identity, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("traffic acknowledgement not found")
	}
	return nil
}
func (q *Queue) Stats(identity string) (Stats, error) {
	var s Stats
	var oldest sql.NullInt64
	err := q.db.QueryRow(`SELECT COALESCE(items,0),COALESCE(units,0),COALESCE(storage_bytes,0),
		(SELECT MIN(created_at) FROM batches WHERE identity=?)
		FROM (SELECT 1) LEFT JOIN queue_usage ON kind='traffic' AND identity=? AND identity<>''`, identity, identity).Scan(&s.Batches, &s.Bytes, &s.StorageBytes, &oldest)
	if oldest.Valid {
		t := time.Unix(oldest.Int64, 0).UTC()
		s.Oldest = &t
	}
	return s, err
}

// Identity deliberately excludes credentials and protocol. Key/protocol rotation
// must not strand unacknowledged traffic for the same panel node.
func Identity(host string, nodeID int) string {
	return fmt.Sprintf("%s|%d", strings.TrimSuffix(host, "/"), nodeID)
}

// The single SQLite connection serializes limit changes with enqueue transactions.
// Shrinking limits never evicts existing rows; new writes wait for acknowledgements.
func (q *Queue) SetLimits(traffic, audit int64) error {
	if traffic <= 0 || audit <= 0 {
		return errors.New("invalid queue limit")
	}
	conn, err := q.db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()
	if traffic == q.limit && audit == q.auditLimit {
		return nil
	}
	if _, err = conn.ExecContext(context.Background(), pageLimit(traffic, audit)); err != nil {
		return err
	}
	q.limit, q.auditLimit = traffic, audit
	return nil
}

func pageLimit(traffic, audit int64) string {
	return fmt.Sprintf("PRAGMA max_page_count=%d", (2*(traffic+audit)+(16<<20))/4096)
}

func (q *Queue) PendingItems(ctx context.Context) (int64, error) {
	var n int64
	err := q.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(items),0) FROM queue_usage WHERE identity=''").Scan(&n)
	return n, err
}
