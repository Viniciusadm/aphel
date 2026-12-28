CREATE TABLE ai_agents (
    id CHAR(36) NOT NULL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    record_type VARCHAR(100) NOT NULL,
    instructions TEXT NULL,
    conditions JSON NULL,
    tools JSON NOT NULL,
    tier VARCHAR(20) NOT NULL,
    position INT NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    version INT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_ai_agents_name (name),
    KEY idx_ai_agents_record_type (record_type, enabled, position)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_agent_runs (
    id CHAR(36) NOT NULL PRIMARY KEY,
    agent_id CHAR(36) NOT NULL,
    agent_name VARCHAR(120) NOT NULL,
    record_type VARCHAR(100) NOT NULL,
    record_id CHAR(36) NOT NULL,
    mode VARCHAR(20) NOT NULL,
    status VARCHAR(16) NOT NULL,
    requested_by CHAR(36) NULL,
    output JSON NULL,
    error VARCHAR(1000) NULL,
    started_at DATETIME(6) NOT NULL,
    finished_at DATETIME(6) NULL,
    KEY idx_ai_agent_runs_record (record_type, record_id, started_at),
    KEY idx_ai_agent_runs_agent (agent_id, started_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE ai_agent_run_steps (
    id CHAR(36) NOT NULL PRIMARY KEY,
    run_id CHAR(36) NOT NULL,
    position INT NOT NULL,
    kind VARCHAR(16) NOT NULL,
    tool VARCHAR(120) NULL,
    input JSON NULL,
    output JSON NULL,
    status VARCHAR(16) NOT NULL,
    error VARCHAR(1000) NULL,
    model VARCHAR(120) NULL,
    call_id CHAR(36) NULL,
    started_at DATETIME(6) NOT NULL,
    duration_ms INT UNSIGNED NOT NULL DEFAULT 0,
    UNIQUE KEY uq_ai_agent_run_steps_position (run_id, position),
    CONSTRAINT fk_ai_agent_run_steps_run FOREIGN KEY (run_id) REFERENCES ai_agent_runs (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
