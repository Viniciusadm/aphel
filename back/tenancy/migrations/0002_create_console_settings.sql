CREATE TABLE console_settings (
  id TINYINT UNSIGNED NOT NULL,
  product_name VARCHAR(40) NULL,
  primary_color VARCHAR(7) NULL,
  logo MEDIUMBLOB NULL,
  logo_mime VARCHAR(40) NULL,
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  CONSTRAINT console_settings_single_row CHECK (id = 1)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
