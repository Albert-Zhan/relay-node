CREATE TABLE IF NOT EXISTS portal_site_settings (
 id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
 name VARCHAR(100) NOT NULL,
 tagline VARCHAR(160) NOT NULL,
 description TEXT NOT NULL,
 announcement TEXT NOT NULL,
 support_url VARCHAR(2048) NOT NULL DEFAULT '',
 registration_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT IGNORE INTO portal_site_settings (id,name,tagline,description,announcement,support_url,registration_enabled,updated_at)
 VALUES (1,'Panel','节点订阅与使用情况，一处掌握。','在用户中心查看流量、到期时间与可用节点，管理自己的客户端订阅。','','',FALSE,UTC_TIMESTAMP(6));
CREATE TABLE IF NOT EXISTS portal_accounts (
 user_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
 email VARCHAR(254) CHARACTER SET ascii COLLATE ascii_general_ci NOT NULL UNIQUE,
 password_hash VARCHAR(128) NOT NULL,
 session_version BIGINT NOT NULL DEFAULT 1,
 disabled BOOLEAN NOT NULL DEFAULT FALSE,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 CONSTRAINT fk_portal_account_user FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS portal_audits (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 action VARCHAR(64) NOT NULL,
 ip VARCHAR(64) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 INDEX idx_portal_audits_user_created(user_id,created_at),
 CONSTRAINT fk_portal_audit_user FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
