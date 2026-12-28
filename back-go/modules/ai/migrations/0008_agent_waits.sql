CREATE TABLE ai_agent_waits (
    id CHAR(36) NOT NULL PRIMARY KEY,
    agent_id CHAR(36) NOT NULL,
    record_type VARCHAR(100) NOT NULL,
    record_id CHAR(36) NOT NULL,
    awaited_record_type VARCHAR(100) NOT NULL,
    awaited_record_id CHAR(36) NOT NULL,
    document_type VARCHAR(100) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_ai_agent_waits (record_type, record_id, awaited_record_type, awaited_record_id, document_type),
    KEY idx_ai_agent_waits_awaited (awaited_record_type, awaited_record_id, document_type)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
