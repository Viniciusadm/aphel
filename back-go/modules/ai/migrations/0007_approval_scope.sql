ALTER TABLE ai_agents
    ADD COLUMN approval_scope VARCHAR(20) NOT NULL DEFAULT 'writes' AFTER requires_approval;
