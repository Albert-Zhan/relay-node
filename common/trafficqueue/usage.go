//go:build unix || (windows && windowsdev)

package trafficqueue

import (
	"database/sql"
	"fmt"
)

// Usage is derived from immutable rows. Triggers update it in the same commit
// as inserts/deletes, including acknowledgement rollbacks. The empty identity
// stores the global quota; public enqueue operations require a nonempty one.
func initUsage(tx *sql.Tx) error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS queue_usage (
		kind TEXT NOT NULL, identity TEXT NOT NULL, items INTEGER NOT NULL,
		storage_bytes INTEGER NOT NULL, units INTEGER NOT NULL,
		PRIMARY KEY(kind,identity))`); err != nil {
		return err
	}
	for _, spec := range []struct{ table, kind, units string }{
		{"batches", "traffic", "traffic_bytes"},
		{"audit_events", "audit", "hits"},
	} {
		statements := []string{
			fmt.Sprintf(`CREATE INDEX IF NOT EXISTS idx_%s_identity_time ON %s(identity,created_at)`, spec.table, spec.table),
			fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %s_usage_insert AFTER INSERT ON %s BEGIN
				INSERT INTO queue_usage(kind,identity,items,storage_bytes,units)
				VALUES('%s','',1,NEW.bytes,NEW.%s),('%s',NEW.identity,1,NEW.bytes,NEW.%s)
				ON CONFLICT(kind,identity) DO UPDATE SET
				items=items+excluded.items,storage_bytes=storage_bytes+excluded.storage_bytes,units=units+excluded.units;
			END`, spec.table, spec.table, spec.kind, spec.units, spec.kind, spec.units),
			fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %s_usage_delete AFTER DELETE ON %s BEGIN
				UPDATE queue_usage SET items=items-1,storage_bytes=storage_bytes-OLD.bytes,units=units-OLD.%s
				WHERE kind='%s' AND identity IN ('',OLD.identity);
				DELETE FROM queue_usage WHERE kind='%s' AND identity=OLD.identity AND items=0;
			END`, spec.table, spec.table, spec.units, spec.kind, spec.kind),
			// Reconcile once at startup, also populating older databases without
			// changing their batch IDs, payloads or acknowledgement format.
			fmt.Sprintf(`DELETE FROM queue_usage WHERE kind='%s'`, spec.kind),
			fmt.Sprintf(`INSERT INTO queue_usage SELECT '%s',identity,COUNT(*),SUM(bytes),SUM(%s) FROM %s GROUP BY identity`, spec.kind, spec.units, spec.table),
			fmt.Sprintf(`INSERT INTO queue_usage SELECT '%s','',COALESCE(SUM(items),0),COALESCE(SUM(storage_bytes),0),COALESCE(SUM(units),0) FROM queue_usage WHERE kind='%s'`, spec.kind, spec.kind),
		}
		for _, statement := range statements {
			if _, err := tx.Exec(statement); err != nil {
				return err
			}
		}
	}
	return nil
}

// Reserve equal shares for assigned nodes, including those still starting.
// The global ceiling also covers unacknowledged rows from detached nodes.
func (q *Queue) SetNodeCount(n int) { q.nodes.Store(int64(max(1, n))) }

func (q *Queue) reserve(tx *sql.Tx, kind, identity string, items, size, limit int64) error {
	if items == 0 {
		return nil // idempotent retry, even after a quota reduction
	}
	const maxItems = 100000
	var count, used, localCount, localUsed int64
	err := tx.QueryRow(`SELECT g.items,g.storage_bytes,COALESCE(n.items,0),COALESCE(n.storage_bytes,0)
        FROM queue_usage AS g LEFT JOIN queue_usage AS n ON n.kind=g.kind AND n.identity=?
        WHERE g.kind=? AND g.identity=''`, identity, kind).Scan(&count, &used, &localCount, &localUsed)
	if err != nil {
		return err
	}
	shares := max(1, q.nodes.Load())
	if count+items > maxItems || used+size > limit || localCount+items > maxItems/shares || localUsed+size > limit/shares {
		return ErrFull
	}
	return nil
}
