CREATE TABLE ai_embeddings (
  collection VARCHAR(100) NOT NULL,
  group_id VARCHAR(100) NOT NULL,
  item_id VARCHAR(100) NOT NULL,
  model VARCHAR(120) NOT NULL,
  text_hash CHAR(64) NOT NULL,
  dimensions SMALLINT UNSIGNED NOT NULL,
  vector MEDIUMBLOB NOT NULL,
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (collection, group_id, item_id),
  KEY ai_embeddings_model_index (collection, model)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
