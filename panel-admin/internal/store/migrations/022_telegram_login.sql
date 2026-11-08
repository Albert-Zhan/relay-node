ALTER TABLE telegram_bindings
 ADD COLUMN login_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 ADD COLUMN login_version BIGINT NOT NULL DEFAULT 1;
ALTER TABLE portal_login_sessions ADD COLUMN auth_method VARCHAR(16) NOT NULL DEFAULT 'password';
CREATE TABLE telegram_login_challenges (
 id CHAR(32) CHARACTER SET ascii COLLATE ascii_bin NOT NULL PRIMARY KEY,
 browser_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 verification_code CHAR(8) NOT NULL,
 status VARCHAR(16) NOT NULL DEFAULT 'pending',
 ip VARCHAR(64) NOT NULL,
 browser_label VARCHAR(64) NOT NULL,
 user_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 telegram_id BIGINT NOT NULL DEFAULT 0,
 session_version BIGINT NOT NULL DEFAULT 0,
 mfa_version BIGINT NOT NULL DEFAULT 0,
 binding_version BIGINT NOT NULL DEFAULT 0,
 requires_mfa BOOLEAN NOT NULL DEFAULT FALSE,
 created_at DATETIME(6) NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 approved_at DATETIME(6) NULL,
 used_at DATETIME(6) NULL,
 KEY telegram_login_expiry(expires_at),
 KEY telegram_login_confirmation(telegram_id,verification_code,status),
 KEY telegram_login_user(user_id,status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
