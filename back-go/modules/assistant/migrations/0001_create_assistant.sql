CREATE TABLE assistant_telegram (
    id TINYINT NOT NULL PRIMARY KEY,
    bot_id VARCHAR(64) NOT NULL,
    username VARCHAR(255) NOT NULL,
    name VARCHAR(255) NOT NULL,
    connected_by CHAR(36) NULL,
    connected_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE assistant_links (
    id CHAR(36) NOT NULL PRIMARY KEY,
    user_id CHAR(36) NOT NULL,
    chat_id VARCHAR(64) NOT NULL,
    chat_name VARCHAR(255) NULL,
    context_from DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    UNIQUE KEY uq_assistant_links_chat (chat_id),
    UNIQUE KEY uq_assistant_links_user (user_id),
    CONSTRAINT assistant_links_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE assistant_link_codes (
    code_hash CHAR(64) NOT NULL PRIMARY KEY,
    user_id CHAR(36) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_assistant_link_codes_user (user_id),
    CONSTRAINT assistant_link_codes_user_fk FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE assistant_messages (
    id CHAR(36) NOT NULL PRIMARY KEY,
    link_id CHAR(36) NOT NULL,
    inbound TINYINT(1) NOT NULL,
    body MEDIUMTEXT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    KEY idx_assistant_messages_link (link_id, created_at),
    CONSTRAINT assistant_messages_link_fk FOREIGN KEY (link_id) REFERENCES assistant_links (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE assistant_pending (
    id CHAR(36) NOT NULL PRIMARY KEY,
    link_id CHAR(36) NOT NULL,
    tool VARCHAR(191) NOT NULL,
    input JSON NOT NULL,
    summary TEXT NOT NULL,
    status VARCHAR(16) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    KEY idx_assistant_pending_link (link_id, status),
    CONSTRAINT assistant_pending_link_fk FOREIGN KEY (link_id) REFERENCES assistant_links (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
