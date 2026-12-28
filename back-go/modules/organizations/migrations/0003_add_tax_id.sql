ALTER TABLE organizations
  ADD COLUMN tax_id VARCHAR(14) NULL AFTER email,
  ADD KEY organizations_tax_id_index (tax_id);
