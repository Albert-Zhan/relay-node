CREATE TABLE operations_settings (
 id BIGINT UNSIGNED PRIMARY KEY,
 alerts_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 grace_seconds INT NOT NULL DEFAULT 60,
 node_group_ids TEXT NOT NULL,
 finance_group_ids TEXT NOT NULL,
 daily_finance BOOLEAN NOT NULL DEFAULT FALSE,
 weekly_finance BOOLEAN NOT NULL DEFAULT FALSE,
 monthly_finance BOOLEAN NOT NULL DEFAULT FALSE,
 report_hour_utc INT NOT NULL DEFAULT 1,
 version BIGINT NOT NULL DEFAULT 1,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB;
INSERT INTO operations_settings(id,node_group_ids,finance_group_ids,updated_at) VALUES(1,'[]','[]',UTC_TIMESTAMP(6));
CREATE TABLE node_health_states (
 node_id BIGINT UNSIGNED PRIMARY KEY,
 state VARCHAR(16) NOT NULL,
 notified_state VARCHAR(16) NOT NULL DEFAULT '',
 has_been_healthy BOOLEAN NOT NULL DEFAULT FALSE,
 since_at DATETIME(6) NOT NULL,
 sequence BIGINT NOT NULL DEFAULT 0,
 next_check_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 KEY health_next(next_check_at)
) ENGINE=InnoDB;
CREATE TABLE operation_events (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 kind VARCHAR(24) NOT NULL,
 node_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 sequence BIGINT NOT NULL DEFAULT 0,
 node_state VARCHAR(16) NOT NULL DEFAULT '',
 title VARCHAR(150) NOT NULL,
 body TEXT NOT NULL,
 dedupe_key VARCHAR(160) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 expanded_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL,
 KEY operation_pending(expanded_at,id),
 KEY operation_history(created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
