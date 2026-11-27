CREATE TABLE finance_accounts (
  id CHAR(36) NOT NULL,
  name VARCHAR(150) NOT NULL,
  kind VARCHAR(16) NOT NULL DEFAULT 'bank',
  details VARCHAR(255) NULL,
  opening_balance DECIMAL(18,2) NOT NULL DEFAULT 0,
  is_active TINYINT(1) NOT NULL DEFAULT 1,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE finance_categories (
  id CHAR(36) NOT NULL,
  name VARCHAR(150) NOT NULL,
  direction VARCHAR(8) NOT NULL,
  is_active TINYINT(1) NOT NULL DEFAULT 1,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE finance_plans (
  id CHAR(36) NOT NULL,
  name VARCHAR(150) NOT NULL,
  category_id CHAR(36) NULL,
  account_id CHAR(36) NULL,
  amount_field VARCHAR(64) NOT NULL DEFAULT 'honorarios',
  day_field VARCHAR(64) NULL DEFAULT 'dia_vencimento',
  default_day INT NOT NULL DEFAULT 10,
  days_ahead INT NOT NULL DEFAULT 10,
  is_active TINYINT(1) NOT NULL DEFAULT 1,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  CONSTRAINT finance_plans_category_fk FOREIGN KEY (category_id) REFERENCES finance_categories (id) ON DELETE SET NULL,
  CONSTRAINT finance_plans_account_fk FOREIGN KEY (account_id) REFERENCES finance_accounts (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE finance_entries (
  id CHAR(36) NOT NULL,
  name VARCHAR(255) NOT NULL,
  direction VARCHAR(8) NOT NULL,
  company_id CHAR(36) NULL,
  person_id CHAR(36) NULL,
  counterparty VARCHAR(200) NULL,
  category_id CHAR(36) NULL,
  account_id CHAR(36) NULL,
  amount DECIMAL(18,2) NOT NULL,
  paid_amount DECIMAL(18,2) NOT NULL DEFAULT 0,
  due_on DATE NOT NULL,
  competence DATE NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'open',
  overdue TINYINT(1) NOT NULL DEFAULT 0,
  paid_on DATE NULL,
  document_number VARCHAR(60) NULL,
  plan_id CHAR(36) NULL,
  charge_provider VARCHAR(64) NULL,
  charge_reference VARCHAR(128) NULL,
  charge_url VARCHAR(1000) NULL,
  charge_code TEXT NULL,
  notes TEXT NULL,
  created_by CHAR(36) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY finance_entries_plan_unique (plan_id, company_id, competence),
  KEY finance_entries_due_index (status, due_on),
  KEY finance_entries_company_index (company_id, due_on),
  KEY finance_entries_charge_index (charge_provider, charge_reference),
  CONSTRAINT finance_entries_category_fk FOREIGN KEY (category_id) REFERENCES finance_categories (id) ON DELETE SET NULL,
  CONSTRAINT finance_entries_account_fk FOREIGN KEY (account_id) REFERENCES finance_accounts (id) ON DELETE SET NULL,
  CONSTRAINT finance_entries_plan_fk FOREIGN KEY (plan_id) REFERENCES finance_plans (id) ON DELETE SET NULL,
  CONSTRAINT finance_entries_creator_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE finance_payments (
  id CHAR(36) NOT NULL,
  name VARCHAR(255) NOT NULL,
  entry_id CHAR(36) NOT NULL,
  amount DECIMAL(18,2) NOT NULL,
  paid_on DATE NOT NULL,
  account_id CHAR(36) NULL,
  method VARCHAR(16) NOT NULL DEFAULT 'transfer',
  external_id VARCHAR(128) NULL,
  notes VARCHAR(500) NULL,
  created_by CHAR(36) NULL,
  created_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  updated_at DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
  PRIMARY KEY (id),
  UNIQUE KEY finance_payments_external_unique (entry_id, external_id),
  KEY finance_payments_entry_index (entry_id),
  CONSTRAINT finance_payments_entry_fk FOREIGN KEY (entry_id) REFERENCES finance_entries (id) ON DELETE CASCADE,
  CONSTRAINT finance_payments_account_fk FOREIGN KEY (account_id) REFERENCES finance_accounts (id) ON DELETE SET NULL,
  CONSTRAINT finance_payments_creator_fk FOREIGN KEY (created_by) REFERENCES users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
