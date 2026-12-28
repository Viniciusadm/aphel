CREATE TABLE messaging_message_html (
  message_id CHAR(36) NOT NULL,
  designed TINYINT(1) NOT NULL DEFAULT 0,
  html MEDIUMTEXT NOT NULL,
  PRIMARY KEY (message_id),
  CONSTRAINT messaging_message_html_message_fk FOREIGN KEY (message_id) REFERENCES messaging_messages (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
