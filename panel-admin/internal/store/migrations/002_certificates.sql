CREATE TABLE IF NOT EXISTS certificates (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 name VARCHAR(100) NOT NULL,
 source VARCHAR(16) NOT NULL,
 domains TEXT NOT NULL,
 provider VARCHAR(32) NOT NULL DEFAULT '',
 config_cipher BLOB NOT NULL,
 account_cipher MEDIUMBLOB NULL,
 config_version BIGINT UNSIGNED NOT NULL DEFAULT 1,
 revision BIGINT UNSIGNED NOT NULL DEFAULT 0,
 fingerprint CHAR(64) NOT NULL DEFAULT '',
 not_before DATETIME(6) NULL,
 not_after DATETIME(6) NULL,
 renew_at DATETIME(6) NULL,
 next_check_at DATETIME(6) NOT NULL,
 failures INT NOT NULL DEFAULT 0,
 last_error VARCHAR(200) NOT NULL DEFAULT '',
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 INDEX idx_certificates_due(source,next_check_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS certificate_versions (
 certificate_id BIGINT UNSIGNED NOT NULL,
 revision BIGINT UNSIGNED NOT NULL,
 fullchain MEDIUMTEXT NOT NULL,
 key_cipher MEDIUMBLOB NOT NULL,
 fingerprint CHAR(64) NOT NULL,
 not_before DATETIME(6) NOT NULL,
 not_after DATETIME(6) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(certificate_id,revision),
 CONSTRAINT fk_cert_version FOREIGN KEY(certificate_id) REFERENCES certificates(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE IF NOT EXISTS node_certificates (
 node_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
 certificate_id BIGINT UNSIGNED NOT NULL,
 applied_revision BIGINT UNSIGNED NOT NULL DEFAULT 0,
 fingerprint CHAR(64) NOT NULL DEFAULT '',
 status VARCHAR(32) NOT NULL DEFAULT 'waiting',
 last_error VARCHAR(100) NOT NULL DEFAULT '',
 reported_at DATETIME(6) NULL,
 CONSTRAINT fk_node_cert_node FOREIGN KEY(node_id) REFERENCES nodes(id),
 CONSTRAINT fk_node_cert_profile FOREIGN KEY(certificate_id) REFERENCES certificates(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
