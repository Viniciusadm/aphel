ALTER TABLE connector_folders
    ADD COLUMN filing_root VARCHAR(500) NULL AFTER include_subfolders,
    ADD COLUMN filing_accepted VARCHAR(500) NULL AFTER filing_root,
    ADD COLUMN filing_unaccepted VARCHAR(500) NULL AFTER filing_accepted;

ALTER TABLE connector_files
    ADD COLUMN filing_status VARCHAR(16) NULL AFTER record_id,
    ADD COLUMN filing_target VARCHAR(1000) NULL AFTER filing_status,
    ADD COLUMN filing_root VARCHAR(500) NULL AFTER filing_target,
    ADD COLUMN filing_message VARCHAR(1000) NULL AFTER filing_root;
