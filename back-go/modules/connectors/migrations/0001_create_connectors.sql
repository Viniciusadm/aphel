CREATE TABLE connectors (
    id CHAR(36) NOT NULL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    token_prefix VARCHAR(16) NOT NULL,
    token_hash CHAR(64) NOT NULL,
    sources JSON NULL,
    agent_version VARCHAR(40) NULL,
    agent_host VARCHAR(255) NULL,
    last_seen_at DATETIME(6) NULL,
    created_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_connectors_name (name),
    UNIQUE KEY uq_connectors_token_hash (token_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE connector_folders (
    id CHAR(36) NOT NULL PRIMARY KEY,
    connector_id CHAR(36) NOT NULL,
    name VARCHAR(120) NOT NULL,
    path VARCHAR(500) NOT NULL,
    intake VARCHAR(160) NOT NULL,
    include_subfolders BOOLEAN NOT NULL DEFAULT FALSE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    position INT NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_connector_folders_path (connector_id, path),
    CONSTRAINT fk_connector_folders_connector FOREIGN KEY (connector_id) REFERENCES connectors (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE connector_files (
    id CHAR(36) NOT NULL PRIMARY KEY,
    connector_id CHAR(36) NOT NULL,
    folder_id CHAR(36) NULL,
    relative_path VARCHAR(1000) NOT NULL,
    checksum CHAR(64) NOT NULL,
    size BIGINT UNSIGNED NOT NULL DEFAULT 0,
    file_id CHAR(36) NULL,
    status VARCHAR(16) NOT NULL,
    message VARCHAR(1000) NULL,
    record_type VARCHAR(100) NULL,
    record_id CHAR(36) NULL,
    received_at DATETIME(6) NOT NULL,
    UNIQUE KEY uq_connector_files_checksum (connector_id, checksum),
    KEY idx_connector_files_received (connector_id, received_at),
    CONSTRAINT fk_connector_files_connector FOREIGN KEY (connector_id) REFERENCES connectors (id) ON DELETE CASCADE,
    CONSTRAINT fk_connector_files_folder FOREIGN KEY (folder_id) REFERENCES connector_folders (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE connector_requests (
    id CHAR(36) NOT NULL PRIMARY KEY,
    connector_id CHAR(36) NULL,
    source VARCHAR(100) NOT NULL,
    query VARCHAR(100) NOT NULL,
    params JSON NOT NULL,
    status VARCHAR(16) NOT NULL,
    result JSON NULL,
    error VARCHAR(1000) NULL,
    claimed_by CHAR(36) NULL,
    requested_at DATETIME(6) NOT NULL,
    claimed_at DATETIME(6) NULL,
    finished_at DATETIME(6) NULL,
    KEY idx_connector_requests_status (status, requested_at),
    CONSTRAINT fk_connector_requests_connector FOREIGN KEY (connector_id) REFERENCES connectors (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
