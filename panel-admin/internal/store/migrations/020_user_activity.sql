CREATE TABLE activity_settings (
 id INT NOT NULL PRIMARY KEY,
 subscription_retention_days INT NOT NULL DEFAULT 365,
 daily_report_hour_utc INT NOT NULL DEFAULT 1,
 version BIGINT NOT NULL DEFAULT 1,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB;
INSERT INTO activity_settings(id,updated_at) VALUES(1,UTC_TIMESTAMP(6));
CREATE TABLE subscription_accesses (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 client VARCHAR(64) NOT NULL DEFAULT '',
 format VARCHAR(32) NOT NULL,
 ip VARCHAR(64) NOT NULL,
 status INT NOT NULL,
 created_at DATETIME(6) NOT NULL,
 KEY subscription_access_user(user_id,created_at,id),
 KEY subscription_access_created(created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
ALTER TABLE notification_preferences ADD COLUMN daily_usage BOOLEAN NOT NULL DEFAULT FALSE;
CREATE TABLE user_usage_reports (
 user_id BIGINT UNSIGNED NOT NULL,
 day DATE NOT NULL,
 upload BIGINT NOT NULL,
 download BIGINT NOT NULL,
 billed_upload BIGINT NOT NULL,
 billed_download BIGINT NOT NULL,
 billing_complete BOOLEAN NOT NULL,
 created_at DATETIME(6) NOT NULL,
 PRIMARY KEY(user_id,day),
 KEY usage_report_created(created_at)
) ENGINE=InnoDB;
