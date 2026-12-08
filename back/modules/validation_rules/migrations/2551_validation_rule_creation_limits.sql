ALTER TABLE validation_rules
  ADD COLUMN max_records INT NULL AFTER applies_on,
  ADD COLUMN window_minutes INT NULL AFTER max_records;

CREATE TABLE validation_rule_creations (
  record_type VARCHAR(64) NOT NULL,
  user_id CHAR(36) NOT NULL,
  created_at DATETIME(6) NOT NULL,
  KEY validation_rule_creations_lookup_index (record_type, user_id, created_at),
  KEY validation_rule_creations_age_index (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
