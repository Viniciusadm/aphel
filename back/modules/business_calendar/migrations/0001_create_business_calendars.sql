CREATE TABLE business_calendars (
  id CHAR(36) NOT NULL,
  name VARCHAR(120) NOT NULL,
  timezone VARCHAR(64) NOT NULL,
  weekly_hours JSON NOT NULL,
  is_default BOOLEAN NOT NULL DEFAULT FALSE,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY business_calendars_name_unique (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE business_calendar_closures (
  calendar_id CHAR(36) NOT NULL,
  closed_on DATE NOT NULL,
  name VARCHAR(120) NOT NULL,
  yearly BOOLEAN NOT NULL DEFAULT FALSE,
  PRIMARY KEY (calendar_id, closed_on),
  CONSTRAINT business_calendar_closures_calendar_fk FOREIGN KEY (calendar_id) REFERENCES business_calendars (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE business_calendar_teams (
  team_id CHAR(36) NOT NULL,
  calendar_id CHAR(36) NOT NULL,
  PRIMARY KEY (team_id),
  KEY business_calendar_teams_calendar_fk_index (calendar_id),
  CONSTRAINT business_calendar_teams_team_fk FOREIGN KEY (team_id) REFERENCES teams (id) ON DELETE CASCADE,
  CONSTRAINT business_calendar_teams_calendar_fk FOREIGN KEY (calendar_id) REFERENCES business_calendars (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
