CREATE TABLE ticket_service_tasks (
    ticket_id CHAR(36) NOT NULL,
    service_id CHAR(36) NOT NULL,
    template_key VARCHAR(120) NOT NULL,
    task_id CHAR(36) NULL,
    ai_can_complete TINYINT(1) NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (ticket_id, service_id, template_key),
    KEY idx_ticket_service_tasks_task (task_id),
    CONSTRAINT fk_ticket_service_tasks_ticket FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
