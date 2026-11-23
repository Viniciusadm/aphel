ALTER TABLE workflow
  ADD COLUMN record_type VARCHAR(100) NOT NULL DEFAULT 'deals.deal' AFTER id;

ALTER TABLE workflow
  ALTER COLUMN record_type DROP DEFAULT,
  DROP KEY pipelines_position_index,
  ADD KEY pipelines_record_type_position_index (record_type, position);

UPDATE workflow_stages SET kind = 'done' WHERE kind = 'won';
UPDATE workflow_stages SET kind = 'canceled' WHERE kind = 'lost';
