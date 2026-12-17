CREATE TABLE ai_knowledge_rules (
    id CHAR(36) NOT NULL PRIMARY KEY,
    body TEXT NOT NULL,
    scope_kind VARCHAR(40) NOT NULL,
    scope_id VARCHAR(120) NOT NULL DEFAULT '',
    package_key VARCHAR(120) NULL,
    source_record_type VARCHAR(100) NULL,
    source_record_id CHAR(36) NULL,
    created_by CHAR(36) NULL,
    updated_by CHAR(36) NULL,
    used_count BIGINT UNSIGNED NOT NULL DEFAULT 0,
    last_used_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    removed_at DATETIME(6) NULL,
    UNIQUE KEY uq_ai_knowledge_rules_package (package_key),
    KEY idx_ai_knowledge_rules_scope (removed_at, scope_kind, scope_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_knowledge_changes (
    id CHAR(36) NOT NULL PRIMARY KEY,
    rule_id CHAR(36) NOT NULL,
    action VARCHAR(20) NOT NULL,
    before_value JSON NULL,
    after_value JSON NULL,
    changed_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_ai_knowledge_changes_rule (rule_id, created_at),
    KEY idx_ai_knowledge_changes_recent (created_at),
    CONSTRAINT fk_ai_knowledge_changes_rule FOREIGN KEY (rule_id) REFERENCES ai_knowledge_rules (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_knowledge_uses (
    record_type VARCHAR(100) NOT NULL,
    record_id CHAR(36) NOT NULL,
    kind VARCHAR(20) NOT NULL,
    item_id VARCHAR(64) NOT NULL,
    title VARCHAR(300) NOT NULL,
    task VARCHAR(120) NOT NULL DEFAULT '',
    times INT UNSIGNED NOT NULL DEFAULT 1,
    first_used_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    last_used_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (record_type, record_id, kind, item_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
