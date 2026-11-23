CREATE TABLE tickets (
    id CHAR(36) NOT NULL PRIMARY KEY,
    number BIGINT UNSIGNED NOT NULL,
    subject VARCHAR(255) NOT NULL,
    description TEXT NULL,
    requester_id CHAR(36) NULL,
    organization_id CHAR(36) NULL,
    channel VARCHAR(20) NOT NULL DEFAULT 'internal',
    service_id CHAR(36) NULL,
    team_id CHAR(36) NULL,
    owner_id CHAR(36) NULL,
    priority VARCHAR(20) NOT NULL DEFAULT 'normal',
    pipeline_id CHAR(36) NULL,
    stage_id CHAR(36) NULL,
    stage_entered_at DATETIME(6) NULL,
    parent_id CHAR(36) NULL,
    root_id CHAR(36) NULL,
    first_response_at DATETIME(6) NULL,
    resolved_at DATETIME(6) NULL,
    closed_at DATETIME(6) NULL,
    reopened_count INT UNSIGNED NOT NULL DEFAULT 0,
    created_by CHAR(36) NULL,
    archived_at DATETIME(6) NULL,
    deleted_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_tickets_number (number),
    KEY idx_tickets_stage (pipeline_id, stage_id, deleted_at),
    KEY idx_tickets_team (team_id, deleted_at),
    KEY idx_tickets_owner (owner_id, deleted_at),
    KEY idx_tickets_requester (requester_id),
    KEY idx_tickets_organization (organization_id),
    KEY idx_tickets_service (service_id),
    KEY idx_tickets_parent (parent_id),
    KEY idx_tickets_root (root_id),
    KEY idx_tickets_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ticket_sequence (
    id TINYINT UNSIGNED NOT NULL PRIMARY KEY,
    next_number BIGINT UNSIGNED NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO ticket_sequence (id, next_number) VALUES (1, 1);
