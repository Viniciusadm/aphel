ALTER TABLE people
  ADD COLUMN tax_id VARCHAR(14) NULL AFTER mobile,
  ADD KEY people_tax_id_index (tax_id);
