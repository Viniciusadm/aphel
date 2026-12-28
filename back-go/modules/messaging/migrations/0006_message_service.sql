ALTER TABLE messaging_messages ADD COLUMN sent_by_service VARCHAR(64) NULL AFTER sent_by_user_id;
