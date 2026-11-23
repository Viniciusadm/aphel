ALTER TABLE notes
  ADD COLUMN parent_id CHAR(36) NULL AFTER record_id,
  ADD KEY notes_parent_index (parent_id, created_at);
