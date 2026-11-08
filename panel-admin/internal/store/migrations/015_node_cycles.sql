ALTER TABLE nodes
 ADD COLUMN traffic_reset_day INT NOT NULL DEFAULT 0,
 ADD COLUMN traffic_cycle_started_at DATETIME(6) NULL,
 ADD COLUMN next_traffic_reset_at DATETIME(6) NULL,
 ADD COLUMN last_traffic_reset_at DATETIME(6) NULL;
CREATE TABLE node_traffic_cycles (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 node_id BIGINT UNSIGNED NOT NULL,
 started_at DATETIME(6) NULL,
 boundary_at DATETIME(6) NOT NULL,
 upload BIGINT NOT NULL,
 download BIGINT NOT NULL,
 reason VARCHAR(16) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 UNIQUE KEY node_cycle_boundary(node_id,boundary_at),
 KEY node_cycle_owner(node_id,id)
) ENGINE=InnoDB;
