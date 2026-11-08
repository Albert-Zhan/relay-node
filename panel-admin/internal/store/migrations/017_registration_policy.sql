CREATE TABLE registration_policies (
 id BIGINT UNSIGNED PRIMARY KEY,
 captcha_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 domain_mode VARCHAR(8) NOT NULL DEFAULT 'off',
 domains TEXT NOT NULL,
 version BIGINT NOT NULL DEFAULT 1,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB;
INSERT INTO registration_policies(id,domains,updated_at) VALUES(1,'[]',UTC_TIMESTAMP(6));
ALTER TABLE email_challenges ADD COLUMN captcha_policy_version BIGINT NOT NULL DEFAULT 0;
