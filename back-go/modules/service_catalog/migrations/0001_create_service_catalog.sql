CREATE TABLE service_catalog_services (
    id CHAR(36) NOT NULL PRIMARY KEY,
    name VARCHAR(160) NOT NULL,
    description TEXT NULL,
    team_id CHAR(36) NULL,
    default_priority VARCHAR(20) NOT NULL DEFAULT 'normal',
    execution_mode VARCHAR(20) NOT NULL DEFAULT 'manual',
    required_info TEXT NULL,
    ai_instructions TEXT NULL,
    customer_requestable TINYINT(1) NOT NULL DEFAULT 0,
    archived_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    KEY idx_service_catalog_services_team (team_id),
    KEY idx_service_catalog_services_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
