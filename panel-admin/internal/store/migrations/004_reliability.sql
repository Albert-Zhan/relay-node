CREATE TABLE IF NOT EXISTS traffic_remainders (
 node_id BIGINT UNSIGNED NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 upload_remainder BIGINT NOT NULL DEFAULT 0,
 download_remainder BIGINT NOT NULL DEFAULT 0,
 PRIMARY KEY(node_id,user_id)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS traffic_receipts (
 node_id BIGINT UNSIGNED NOT NULL,
 batch_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 payload_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(node_id,batch_id)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS node_runtimes (
 node_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
 observed_at BIGINT NOT NULL,
 last_seen_at DATETIME(6) NOT NULL,
 state VARCHAR(32) NOT NULL,
 listener_ready BOOLEAN NOT NULL,
 applied_config_revision VARCHAR(64) NOT NULL,
 rules_disabled BOOLEAN NOT NULL,
 applied_rules_revision VARCHAR(64) NOT NULL,
 xrayr_version VARCHAR(64) NOT NULL,
 core_version VARCHAR(64) NOT NULL,
 report_interval INT NOT NULL,
 pending_batches BIGINT NOT NULL,
 pending_bytes BIGINT NOT NULL,
 unsaved_bytes BIGINT NOT NULL,
 oldest_pending_at DATETIME(6) NULL,
 storage_bytes BIGINT NOT NULL,
 last_error VARCHAR(64) NOT NULL,
 traffic_error VARCHAR(64) NOT NULL,
 storage_error VARCHAR(64) NOT NULL,
 INDEX idx_node_runtimes_seen(last_seen_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
