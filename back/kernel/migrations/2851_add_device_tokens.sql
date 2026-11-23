ALTER TABLE api_tokens
  ADD COLUMN kind VARCHAR(16) NOT NULL DEFAULT 'personal' AFTER created_by,
  ADD COLUMN pairing_code_hash CHAR(64) NULL AFTER token_hash,
  ADD COLUMN pairing_expires_at DATETIME(6) NULL AFTER pairing_code_hash,
  ADD UNIQUE KEY api_tokens_pairing_code_unique (pairing_code_hash),
  ADD KEY api_tokens_kind_index (kind, created_at);
