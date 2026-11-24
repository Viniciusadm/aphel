ALTER TABLE ai_agents
    ADD COLUMN success_conditions JSON NULL AFTER tools,
    ADD COLUMN requires_approval BOOLEAN NOT NULL DEFAULT TRUE AFTER success_conditions,
    ADD COLUMN max_steps SMALLINT UNSIGNED NOT NULL DEFAULT 6 AFTER requires_approval;

ALTER TABLE ai_agent_runs
    ADD COLUMN pending_action_id CHAR(36) NULL AFTER error,
    ADD COLUMN pending_action JSON NULL AFTER pending_action_id,
    ADD UNIQUE KEY uq_ai_agent_runs_pending_action (pending_action_id),
    ADD KEY idx_ai_agent_runs_mode (record_type, record_id, mode);
