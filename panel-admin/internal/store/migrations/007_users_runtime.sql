ALTER TABLE node_runtimes
 ADD COLUMN users_status_version INT NOT NULL DEFAULT 0,
 ADD COLUMN applied_users_revision VARCHAR(64) NOT NULL DEFAULT '',
 ADD COLUMN users_error VARCHAR(64) NOT NULL DEFAULT '';
