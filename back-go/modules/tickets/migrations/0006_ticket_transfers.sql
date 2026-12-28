CREATE TABLE ticket_transfers (
    transfer_id CHAR(36) NOT NULL,
    ticket_id CHAR(36) NOT NULL,
    previous_team_id CHAR(36) NULL,
    previous_owner_id CHAR(36) NULL,
    team_id CHAR(36) NULL,
    undone TINYINT(1) NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (transfer_id, ticket_id),
    KEY idx_ticket_transfers_ticket (ticket_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
