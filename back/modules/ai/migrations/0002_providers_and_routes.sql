CREATE TABLE ai_profiles (
  id CHAR(36) NOT NULL,
  name VARCHAR(80) NOT NULL,
  protocol VARCHAR(100) NOT NULL,
  base_url VARCHAR(500) NOT NULL,
  is_active BOOLEAN NOT NULL DEFAULT TRUE,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY ai_profiles_name_unique (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_models (
  id CHAR(36) NOT NULL,
  profile_id CHAR(36) NOT NULL,
  model VARCHAR(120) NOT NULL,
  label VARCHAR(120) NULL,
  capabilities JSON NOT NULL,
  input_price DECIMAL(12,6) NULL,
  output_price DECIMAL(12,6) NULL,
  audio_minute_price DECIMAL(12,6) NULL,
  position INT NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY ai_models_profile_model_unique (profile_id, model),
  CONSTRAINT ai_models_profile_fk FOREIGN KEY (profile_id) REFERENCES ai_profiles (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_routes (
  target VARCHAR(120) NOT NULL,
  model_ids JSON NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (target)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE ai_calls
  CHANGE COLUMN feature task VARCHAR(100) NOT NULL,
  MODIFY COLUMN provider VARCHAR(80) NOT NULL,
  ADD COLUMN profile_id CHAR(36) NULL AFTER task,
  ADD COLUMN record_type VARCHAR(100) NULL,
  ADD COLUMN record_id CHAR(36) NULL,
  ADD COLUMN correlation_id VARCHAR(100) NULL,
  ADD COLUMN attempt TINYINT UNSIGNED NOT NULL DEFAULT 1,
  ADD COLUMN audio_seconds INT UNSIGNED NULL,
  ADD COLUMN cost_usd DECIMAL(14,6) NULL,
  DROP KEY ai_calls_feature_index,
  ADD KEY ai_calls_task_index (task, created_at),
  ADD KEY ai_calls_record_index (record_type, record_id),
  ADD KEY ai_calls_correlation_index (correlation_id);

CREATE TABLE ai_call_payloads (
  call_id CHAR(36) NOT NULL,
  request JSON NOT NULL,
  response JSON NULL,
  expires_at DATETIME(6) NOT NULL,
  PRIMARY KEY (call_id),
  KEY ai_call_payloads_expires_index (expires_at),
  CONSTRAINT ai_call_payloads_call_fk FOREIGN KEY (call_id) REFERENCES ai_calls (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
