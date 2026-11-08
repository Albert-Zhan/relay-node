ALTER TABLE portal_accounts ADD COLUMN email_verified_at DATETIME(6) NULL;
CREATE TABLE email_challenges (
 id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 purpose VARCHAR(16) NOT NULL,
 email VARCHAR(254) NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 session_version BIGINT NOT NULL DEFAULT 0,
 code_hash CHAR(64) NOT NULL,
 attempts INT NOT NULL DEFAULT 0,
 expires_at DATETIME(6) NOT NULL,
 consumed_at DATETIME(6) NULL,
 created_at DATETIME(6) NOT NULL,
 KEY challenge_expiry(expires_at)
) ENGINE=InnoDB;
CREATE TABLE payment_attempts (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 number CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 order_id BIGINT UNSIGNED NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL,
 provider VARCHAR(16) NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 status VARCHAR(24) NOT NULL,
 provider_id VARCHAR(100) NOT NULL DEFAULT '',
 checkout TEXT NOT NULL,
 provider_status VARCHAR(40) NOT NULL DEFAULT '',
 issue VARCHAR(200) NOT NULL DEFAULT '',
 paid_at DATETIME(6) NULL,
 expires_at DATETIME(6) NOT NULL,
 next_check_at DATETIME(6) NOT NULL,
 check_count INT NOT NULL DEFAULT 0,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 UNIQUE KEY payment_order_provider(order_id,provider),
 KEY payment_due(next_check_at),
 KEY payment_owner(user_id,id)
) ENGINE=InnoDB;
CREATE TABLE payment_events (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 attempt_id BIGINT UNSIGNED NOT NULL,
 source VARCHAR(16) NOT NULL,
 status VARCHAR(40) NOT NULL,
 outcome VARCHAR(24) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 KEY payment_event_attempt(attempt_id,id)
) ENGINE=InnoDB;
CREATE TABLE payment_receipts (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 attempt_id BIGINT UNSIGNED NOT NULL UNIQUE,
 provider VARCHAR(16) NOT NULL,
 transaction_id VARCHAR(100) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 amount BIGINT NOT NULL,
 currency CHAR(3) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 UNIQUE KEY payment_transaction(provider,transaction_id)
) ENGINE=InnoDB;
