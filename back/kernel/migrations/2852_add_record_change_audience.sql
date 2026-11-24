ALTER TABLE record_changes
  ADD COLUMN audience_user_id CHAR(36) NULL AFTER record_id;
