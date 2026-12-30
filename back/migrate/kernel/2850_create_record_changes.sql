CREATE TABLE record_changes (
  seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  event_id CHAR(36) NOT NULL,
  event_type VARCHAR(150) NOT NULL,
  record_type VARCHAR(100) NULL,
  record_id CHAR(36) NULL,
  fields JSON NOT NULL,
  occurred_at DATETIME(6) NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (seq),
  UNIQUE KEY record_changes_event_unique (event_id),
  KEY record_changes_record_type_index (record_type, seq),
  KEY record_changes_created_index (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
