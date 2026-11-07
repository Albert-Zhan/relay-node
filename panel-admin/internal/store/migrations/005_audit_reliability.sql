CREATE TABLE IF NOT EXISTS detection_receipts (
 node_id BIGINT UNSIGNED NOT NULL,
 event_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 payload_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(node_id,event_id)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS detection_retentions (
 id INT NOT NULL PRIMARY KEY,
 enabled BOOLEAN NOT NULL DEFAULT FALSE,
 keep_days INT NOT NULL DEFAULT 30,
 batch_size INT NOT NULL DEFAULT 1000,
 interval_minutes INT NOT NULL DEFAULT 60,
 next_run_at DATETIME(6) NOT NULL,
 last_run_at DATETIME(6) NULL,
 last_deleted BIGINT NOT NULL DEFAULT 0,
 total_deleted BIGINT NOT NULL DEFAULT 0,
 last_error VARCHAR(64) NOT NULL DEFAULT '',
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB;
INSERT IGNORE INTO detection_retentions(id,next_run_at,updated_at) VALUES(1,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6));
CREATE TABLE IF NOT EXISTS node_audit_runtimes (
 node_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
 observed_at BIGINT NOT NULL,
 last_seen_at DATETIME(6) NOT NULL,
 pending_events BIGINT NOT NULL,
 pending_hits BIGINT NOT NULL,
 storage_bytes BIGINT NOT NULL,
 buffered_events BIGINT NOT NULL,
 buffered_hits BIGINT NOT NULL,
 dropped_total BIGINT NOT NULL,
 oldest_pending_at DATETIME(6) NULL,
 last_success_at DATETIME(6) NULL,
 last_error VARCHAR(64) NOT NULL,
 storage_error VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
