ALTER TABLE admins
 ADD COLUMN mfa_version BIGINT NOT NULL DEFAULT 1,
 ADD COLUMN totp_cipher BLOB NULL,
 ADD COLUMN totp_enabled_at DATETIME(6) NULL,
 ADD COLUMN totp_last_step BIGINT NOT NULL DEFAULT -1;
CREATE TABLE admin_recovery_codes (
 admin_id BIGINT UNSIGNED NOT NULL,
 code_hash CHAR(64) NOT NULL,
 used_at DATETIME(6) NULL,
 PRIMARY KEY(admin_id,code_hash)
) ENGINE=InnoDB;
CREATE TABLE admin_login_sessions (
 id CHAR(64) PRIMARY KEY,
 admin_id BIGINT UNSIGNED NOT NULL,
 session_version INT NOT NULL,
 created_at DATETIME(6) NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 revoked_at DATETIME(6) NULL,
 KEY admin_session_owner(admin_id,expires_at),
 KEY admin_session_expiry(expires_at)
) ENGINE=InnoDB;
