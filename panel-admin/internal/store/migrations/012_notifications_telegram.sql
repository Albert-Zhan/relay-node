ALTER TABLE users ADD COLUMN notification_traffic_epoch BIGINT NOT NULL DEFAULT 1;
CREATE TABLE notification_preferences (
 user_id BIGINT UNSIGNED PRIMARY KEY,
 email_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 telegram_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 low_traffic BOOLEAN NOT NULL DEFAULT TRUE,
 expiry BOOLEAN NOT NULL DEFAULT TRUE,
 payments BOOLEAN NOT NULL DEFAULT TRUE,
 plans BOOLEAN NOT NULL DEFAULT TRUE,
 tickets BOOLEAN NOT NULL DEFAULT TRUE,
 maintenance BOOLEAN NOT NULL DEFAULT TRUE,
 announcements BOOLEAN NOT NULL DEFAULT TRUE,
 bot_subscription BOOLEAN NOT NULL DEFAULT FALSE,
 low_traffic_percent INT NOT NULL DEFAULT 10,
 expiry_days INT NOT NULL DEFAULT 3,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB;
CREATE TABLE notifications (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 kind VARCHAR(24) NOT NULL,
 title VARCHAR(150) NOT NULL,
 body TEXT NOT NULL,
 dedupe_key VARCHAR(160) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 expanded_at DATETIME(6) NULL,
 read_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL,
 KEY notifications_owner(user_id,id),
 KEY notifications_pending(expanded_at,id),
 KEY notifications_retention(created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE notification_deliveries (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 notification_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 user_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 group_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 telegram_id BIGINT NOT NULL DEFAULT 0,
 channel VARCHAR(16) NOT NULL,
 action VARCHAR(40) NOT NULL,
 payload_cipher MEDIUMBLOB NULL,
 dedupe_key VARCHAR(160) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 priority INT NOT NULL DEFAULT 20,
 status VARCHAR(16) NOT NULL DEFAULT 'pending',
 attempts INT NOT NULL DEFAULT 0,
 next_attempt_at DATETIME(6) NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 lease_token CHAR(64) NOT NULL DEFAULT '',
 lease_until DATETIME(6) NULL,
 last_error VARCHAR(80) NOT NULL DEFAULT '',
 sent_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 KEY delivery_due(status,next_attempt_at,priority),
 KEY delivery_user(user_id,id),
 KEY delivery_retention(created_at)
) ENGINE=InnoDB;
CREATE TABLE telegram_bindings (
 user_id BIGINT UNSIGNED PRIMARY KEY,
 telegram_id BIGINT NOT NULL UNIQUE,
 username VARCHAR(100) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE telegram_bind_tokens (
 user_id BIGINT UNSIGNED PRIMARY KEY,
 token_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 session_id CHAR(64) NOT NULL,
 session_version BIGINT NOT NULL,
 mfa_version BIGINT NOT NULL,
 expires_at DATETIME(6) NOT NULL
) ENGINE=InnoDB;
CREATE TABLE telegram_updates (
 update_id BIGINT PRIMARY KEY,
 body_hash CHAR(64) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 KEY telegram_update_retention(created_at)
) ENGINE=InnoDB;
CREATE TABLE telegram_groups (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 chat_id BIGINT NOT NULL UNIQUE,
 title VARCHAR(150) NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 quiet BOOLEAN NOT NULL DEFAULT TRUE,
 welcome_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 welcome_text VARCHAR(1500) NOT NULL DEFAULT '',
 approve_join_requests BOOLEAN NOT NULL DEFAULT FALSE,
 require_binding BOOLEAN NOT NULL DEFAULT FALSE,
 require_active BOOLEAN NOT NULL DEFAULT FALSE,
 kick_on_unbind BOOLEAN NOT NULL DEFAULT FALSE,
 kick_on_expired BOOLEAN NOT NULL DEFAULT FALSE,
 reject_bots BOOLEAN NOT NULL DEFAULT FALSE,
 delete_links BOOLEAN NOT NULL DEFAULT FALSE,
 blocked_terms TEXT NOT NULL,
 admin_commands BOOLEAN NOT NULL DEFAULT FALSE,
 announcements BOOLEAN NOT NULL DEFAULT FALSE,
 version BIGINT NOT NULL DEFAULT 1,
 last_checked_at DATETIME(6) NULL,
 last_error VARCHAR(80) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE telegram_members (
 group_id BIGINT UNSIGNED NOT NULL,
 telegram_id BIGINT NOT NULL,
 status VARCHAR(24) NOT NULL,
 next_check_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 PRIMARY KEY(group_id,telegram_id),
 KEY telegram_member_check(next_check_at)
) ENGINE=InnoDB;
CREATE TABLE telegram_moderation_logs (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 group_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 actor_id BIGINT NOT NULL DEFAULT 0,
 target_id BIGINT NOT NULL DEFAULT 0,
 action VARCHAR(40) NOT NULL,
 outcome VARCHAR(24) NOT NULL,
 reason VARCHAR(80) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL,
 KEY moderation_group(group_id,id),
 KEY moderation_retention(created_at)
) ENGINE=InnoDB;
CREATE TABLE notification_broadcasts (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 kind VARCHAR(24) NOT NULL,
 title VARCHAR(150) NOT NULL,
 body TEXT NOT NULL,
 audience VARCHAR(16) NOT NULL,
 node_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 group_ids TEXT NOT NULL,
 dedupe_key VARCHAR(160) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 status VARCHAR(16) NOT NULL DEFAULT 'pending',
 cursor_user_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 cursor_group_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 delivered_count BIGINT NOT NULL DEFAULT 0,
 starts_at DATETIME(6) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 KEY broadcast_pending(status,starts_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
