CREATE TABLE IF NOT EXISTS user_subscriptions (
 user_id BIGINT UNSIGNED NOT NULL PRIMARY KEY,
 token_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 token_cipher BLOB NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 UNIQUE KEY uq_subscription_token(token_hash)
) ENGINE=InnoDB;
