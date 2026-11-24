CREATE TABLE messaging_conversation_links (
  conversation_id CHAR(36) NOT NULL,
  record_type VARCHAR(100) NOT NULL,
  record_id CHAR(36) NOT NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (conversation_id, record_type, record_id),
  KEY messaging_conversation_links_record_index (record_type, record_id),
  CONSTRAINT messaging_conversation_links_conversation_fk FOREIGN KEY (conversation_id) REFERENCES messaging_conversations (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO messaging_conversation_links (conversation_id, record_type, record_id)
SELECT id, 'people.person', contact_id FROM messaging_conversations WHERE contact_id IS NOT NULL;

INSERT INTO messaging_conversation_links (conversation_id, record_type, record_id)
SELECT id, 'deals.deal', deal_id FROM messaging_conversations WHERE deal_id IS NOT NULL;

ALTER TABLE messaging_conversations
  DROP INDEX messaging_conversations_contact_index,
  DROP INDEX messaging_conversations_deal_index,
  DROP COLUMN contact_id,
  DROP COLUMN deal_id;

ALTER TABLE messaging_messages
  ADD COLUMN content JSON NULL AFTER message_type,
  ADD COLUMN option_id VARCHAR(255) NULL AFTER content;

CREATE TABLE messaging_attachments (
  id CHAR(36) NOT NULL,
  message_id CHAR(36) NOT NULL,
  kind VARCHAR(20) NOT NULL,
  mime_type VARCHAR(127) NULL,
  filename VARCHAR(255) NULL,
  size BIGINT UNSIGNED NULL,
  file_id CHAR(36) NULL,
  media_ref VARCHAR(500) NULL,
  status VARCHAR(16) NOT NULL,
  error VARCHAR(500) NULL,
  transcript MEDIUMTEXT NULL,
  transcript_status VARCHAR(16) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  KEY messaging_attachments_message_index (message_id),
  KEY messaging_attachments_file_index (file_id),
  KEY messaging_attachments_status_index (status),
  CONSTRAINT messaging_attachments_message_fk FOREIGN KEY (message_id) REFERENCES messaging_messages (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
