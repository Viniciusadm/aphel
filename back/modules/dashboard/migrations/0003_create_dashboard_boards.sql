CREATE TABLE dashboard_boards (
  id CHAR(36) NOT NULL,
  name VARCHAR(120) NOT NULL,
  team_id CHAR(36) NULL,
  period JSON NOT NULL,
  pages JSON NOT NULL,
  rotation_seconds SMALLINT UNSIGNED NOT NULL DEFAULT 30,
  refresh_seconds SMALLINT UNSIGNED NOT NULL DEFAULT 60,
  created_by CHAR(36) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY dashboard_boards_name_unique (name),
  CONSTRAINT dashboard_boards_team_fk FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE dashboard_board_devices (
  board_id CHAR(36) NOT NULL,
  device_id CHAR(36) NOT NULL,
  PRIMARY KEY (board_id, device_id),
  KEY dashboard_board_devices_device_index (device_id),
  CONSTRAINT dashboard_board_devices_board_fk FOREIGN KEY (board_id) REFERENCES dashboard_boards (id) ON DELETE CASCADE,
  CONSTRAINT dashboard_board_devices_device_fk FOREIGN KEY (device_id) REFERENCES api_tokens (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
