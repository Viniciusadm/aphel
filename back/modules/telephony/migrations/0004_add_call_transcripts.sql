ALTER TABLE activity_calls
  ADD COLUMN recording_file_id CHAR(36) NULL AFTER recording_url,
  ADD COLUMN transcript MEDIUMTEXT NULL AFTER recording_file_id,
  ADD COLUMN transcript_status VARCHAR(16) NULL AFTER transcript,
  ADD COLUMN transcribed_at DATETIME(6) NULL AFTER transcript_status,
  ADD KEY activity_calls_recording_file_index (recording_file_id);
