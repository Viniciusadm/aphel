ALTER TABLE tickets
    ADD COLUMN kind VARCHAR(16) NOT NULL DEFAULT 'request',
    ADD COLUMN sender VARCHAR(400) NULL,
    ADD KEY idx_tickets_kind (kind, deleted_at);

UPDATE tickets SET kind = 'internal', updated_at = updated_at
WHERE no_reply = 1 AND organization_id IS NULL AND requester_id IS NULL;

UPDATE tickets t JOIN ticket_inbound i ON i.ticket_id = t.id
SET t.sender = IF(i.sender_name IS NULL OR i.sender_name = '', i.sender, CONCAT(LEFT(i.sender_name, 120), ' <', i.sender, '>')),
    t.updated_at = t.updated_at
WHERE t.kind = 'internal' AND i.sender IS NOT NULL;
