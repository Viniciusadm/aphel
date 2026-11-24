CREATE TABLE ai_field_rules (
    id CHAR(36) NOT NULL PRIMARY KEY,
    record_type VARCHAR(100) NOT NULL,
    field_key VARCHAR(100) NOT NULL,
    kind VARCHAR(20) NOT NULL,
    instructions TEXT NULL,
    threshold TINYINT UNSIGNED NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_ai_field_rules_field (record_type, field_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_field_runs (
    id CHAR(36) NOT NULL PRIMARY KEY,
    record_type VARCHAR(100) NOT NULL,
    record_id CHAR(36) NOT NULL,
    trigger_kind VARCHAR(20) NOT NULL,
    input_text TEXT NOT NULL,
    model VARCHAR(120) NULL,
    status VARCHAR(16) NOT NULL,
    error VARCHAR(500) NULL,
    requested_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_ai_field_runs_record (record_type, record_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_field_decisions (
    id CHAR(36) NOT NULL PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    record_type VARCHAR(100) NOT NULL,
    record_id CHAR(36) NOT NULL,
    field_key VARCHAR(100) NOT NULL,
    kind VARCHAR(20) NOT NULL,
    value JSON NULL,
    value_label VARCHAR(255) NULL,
    confidence TINYINT UNSIGNED NOT NULL,
    threshold TINYINT UNSIGNED NOT NULL,
    rationale VARCHAR(500) NULL,
    status VARCHAR(16) NOT NULL,
    model VARCHAR(120) NOT NULL,
    call_id CHAR(36) NULL,
    resolved_by CHAR(36) NULL,
    resolved_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_ai_field_decisions_record (record_type, record_id, field_key, created_at),
    KEY idx_ai_field_decisions_status (status, created_at),
    CONSTRAINT fk_ai_field_decisions_run FOREIGN KEY (run_id) REFERENCES ai_field_runs (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_field_examples (
    id CHAR(36) NOT NULL PRIMARY KEY,
    record_type VARCHAR(100) NOT NULL,
    field_key VARCHAR(100) NOT NULL,
    decision_id CHAR(36) NULL,
    input_text TEXT NOT NULL,
    ai_value JSON NULL,
    ai_label VARCHAR(255) NULL,
    correct_value JSON NULL,
    correct_label VARCHAR(255) NULL,
    note VARCHAR(500) NULL,
    status VARCHAR(16) NOT NULL,
    version INT UNSIGNED NOT NULL DEFAULT 1,
    created_by CHAR(36) NULL,
    reviewed_by CHAR(36) NULL,
    reviewed_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    KEY idx_ai_field_examples_field (record_type, field_key, status, updated_at),
    KEY idx_ai_field_examples_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
