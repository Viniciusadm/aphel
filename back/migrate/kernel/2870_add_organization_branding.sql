ALTER TABLE organization_settings
  ADD COLUMN logo_dark_file_id CHAR(36) NULL AFTER logo_file_id,
  ADD COLUMN icon_file_id CHAR(36) NULL AFTER logo_dark_file_id,
  ADD COLUMN login_image_file_id CHAR(36) NULL AFTER icon_file_id,
  ADD COLUMN branding JSON NOT NULL DEFAULT (JSON_OBJECT()) AFTER primary_color;
