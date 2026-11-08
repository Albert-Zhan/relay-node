CREATE TABLE node_billing_policies (
 id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
 node_id BIGINT UNSIGNED NOT NULL,
 base_rate_millis BIGINT NOT NULL,
 timezone VARCHAR(64) NOT NULL,
 periods JSON NOT NULL,
 effective_at DATETIME(6) NOT NULL,
 created_by BIGINT UNSIGNED NOT NULL DEFAULT 0,
 KEY billing_node_time(node_id,effective_at,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT INTO node_billing_policies(node_id,base_rate_millis,timezone,periods,effective_at)
 SELECT id,rate_millis,'UTC',JSON_ARRAY(),'1970-01-01 00:00:00' FROM nodes;
ALTER TABLE daily_usage
 ADD COLUMN billed_upload BIGINT NOT NULL DEFAULT 0,
 ADD COLUMN billed_download BIGINT NOT NULL DEFAULT 0,
 ADD COLUMN billing_complete BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE traffic_receipts
 ADD COLUMN billing_policy_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 ADD COLUMN rate_millis BIGINT NOT NULL DEFAULT 0,
 ADD COLUMN collected_at DATETIME(6) NULL;
