CREATE TABLE customer_portal_access (
  id CHAR(36) NOT NULL,
  person_id CHAR(36) NOT NULL,
  company_id CHAR(36) NOT NULL,
  role VARCHAR(64) NOT NULL,
  invited_at DATETIME(6) NULL,
  created_by CHAR(36) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY customer_portal_access_unique (person_id, company_id),
  KEY customer_portal_access_company_index (company_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
