CREATE TABLE record_dependencies (
    id CHAR(36) NOT NULL PRIMARY KEY,
    record_type VARCHAR(100) NOT NULL,
    record_id CHAR(36) NOT NULL,
    depends_on_type VARCHAR(100) NOT NULL,
    depends_on_id CHAR(36) NOT NULL,
    created_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL,
    UNIQUE KEY uq_record_dependencies_pair (record_type, record_id, depends_on_type, depends_on_id),
    KEY idx_record_dependencies_target (depends_on_type, depends_on_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
