CREATE TABLE IF NOT EXISTS detection_rules (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 name VARCHAR(100) NOT NULL,
 match_type VARCHAR(20) NOT NULL,
 value TEXT NOT NULL,
 action VARCHAR(10) NOT NULL,
 enabled BOOLEAN NOT NULL,
 node_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 deleted_at DATETIME(6) NULL,
 INDEX idx_detection_rules_node(node_id, enabled)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS detection_logs (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 node_id BIGINT UNSIGNED NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 rule_id BIGINT UNSIGNED NOT NULL,
 event_id CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 rule_name VARCHAR(100) NOT NULL,
 destination VARCHAR(512) NOT NULL DEFAULT '',
 action VARCHAR(10) NOT NULL,
 count BIGINT NOT NULL,
 first_seen DATETIME(6) NOT NULL,
 last_seen DATETIME(6) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 UNIQUE KEY idx_detection_event(node_id,event_id),
 INDEX idx_detection_node(node_id,id),
 INDEX idx_detection_user(user_id,id),
 INDEX idx_detection_rule(rule_id,id),
 INDEX idx_detection_created(created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
