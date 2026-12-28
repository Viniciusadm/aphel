CREATE TABLE bot_flows (
    id CHAR(36) NOT NULL PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    channel_ids JSON NOT NULL,
    definition JSON NOT NULL,
    position INT NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    version INT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_bot_flows_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE bot_sessions (
    id CHAR(36) NOT NULL PRIMARY KEY,
    flow_id CHAR(36) NOT NULL,
    flow_name VARCHAR(120) NOT NULL,
    conversation_id CHAR(36) NOT NULL,
    party_type VARCHAR(100) NULL,
    party_id CHAR(36) NULL,
    profile_key VARCHAR(64) NULL,
    state JSON NOT NULL,
    status VARCHAR(16) NOT NULL,
    outcome_note VARCHAR(500) NULL,
    started_at DATETIME(6) NOT NULL,
    last_activity_at DATETIME(6) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    ended_at DATETIME(6) NULL,
    KEY idx_bot_sessions_conversation (conversation_id, status),
    KEY idx_bot_sessions_expiry (status, expires_at),
    KEY idx_bot_sessions_started (started_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE bot_session_steps (
    id CHAR(36) NOT NULL PRIMARY KEY,
    session_id CHAR(36) NOT NULL,
    position INT NOT NULL,
    kind VARCHAR(20) NOT NULL,
    message_id CHAR(36) NULL,
    input TEXT NULL,
    output JSON NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_bot_session_steps_position (session_id, position),
    UNIQUE KEY uq_bot_session_steps_message (message_id),
    CONSTRAINT fk_bot_session_steps_session FOREIGN KEY (session_id) REFERENCES bot_sessions (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
