ALTER TABLE messaging_conversations
  ADD COLUMN handler VARCHAR(64) NULL AFTER assignee_user_id,
  ADD KEY messaging_conversations_handler_index (handler);
