ALTER TABLE messaging_conversations
  ADD COLUMN private_user_id CHAR(36) NULL AFTER handler,
  ADD KEY messaging_conversations_private_user_index (private_user_id);
