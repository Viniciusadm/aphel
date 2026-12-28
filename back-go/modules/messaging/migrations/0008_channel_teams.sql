CREATE TABLE messaging_channel_teams (
  channel_id CHAR(36) NOT NULL,
  team_id CHAR(36) NOT NULL,
  is_main TINYINT(1) NOT NULL DEFAULT 0,
  PRIMARY KEY (channel_id, team_id),
  KEY messaging_channel_teams_team_index (team_id),
  CONSTRAINT messaging_channel_teams_channel_fk FOREIGN KEY (channel_id) REFERENCES messaging_channels (id) ON DELETE CASCADE,
  CONSTRAINT messaging_channel_teams_team_fk FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE messaging_transfers (
  id CHAR(36) NOT NULL,
  conversation_id CHAR(36) NOT NULL,
  from_channel_id CHAR(36) NOT NULL,
  to_channel_id CHAR(36) NOT NULL,
  previous_assignee_id CHAR(36) NULL,
  reason VARCHAR(500) NULL,
  moved_by CHAR(36) NULL,
  moved_at DATETIME(6) NOT NULL,
  undone_at DATETIME(6) NULL,
  PRIMARY KEY (id),
  KEY messaging_transfers_conversation_index (conversation_id, moved_at),
  CONSTRAINT messaging_transfers_conversation_fk FOREIGN KEY (conversation_id) REFERENCES messaging_conversations (id) ON DELETE CASCADE,
  CONSTRAINT messaging_transfers_from_fk FOREIGN KEY (from_channel_id) REFERENCES messaging_channels (id) ON DELETE CASCADE,
  CONSTRAINT messaging_transfers_to_fk FOREIGN KEY (to_channel_id) REFERENCES messaging_channels (id) ON DELETE CASCADE,
  CONSTRAINT messaging_transfers_user_fk FOREIGN KEY (moved_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
