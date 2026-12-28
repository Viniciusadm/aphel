CREATE TABLE ticket_inbound (
    id CHAR(36) NOT NULL PRIMARY KEY,
    subject VARCHAR(255) NOT NULL,
    excerpt TEXT NULL,
    sender VARCHAR(255) NULL,
    sender_name VARCHAR(255) NULL,
    channel VARCHAR(20) NOT NULL DEFAULT 'other',
    conversation_id CHAR(36) NULL,
    contact_id CHAR(36) NULL,
    category VARCHAR(20) NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'classifying',
    reason VARCHAR(30) NULL,
    ticket_id CHAR(36) NULL,
    deleted_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    KEY idx_ticket_inbound_status (status, deleted_at, created_at),
    KEY idx_ticket_inbound_sender (sender),
    KEY idx_ticket_inbound_conversation (conversation_id),
    KEY idx_ticket_inbound_contact (contact_id),
    KEY idx_ticket_inbound_ticket (ticket_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ticket_inbound_senders (
    id CHAR(36) NOT NULL PRIMARY KEY,
    pattern VARCHAR(255) NOT NULL,
    verdict VARCHAR(10) NOT NULL,
    created_by CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_ticket_inbound_senders_pattern (pattern)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
