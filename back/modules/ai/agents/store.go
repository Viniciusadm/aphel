package agents

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/fault"
	"aphel/table"
	"aphel/tenant"
)

const staleWaitsAtOnce = 200

var (
	keptAgents = table.New[Agent]("ai_agents")
	keptRuns   = table.New[run]("ai_agent_runs")
	keptSteps  = table.New[step]("ai_agent_run_steps")
	keptWaits  = table.New[wait]("ai_agent_waits")
)

func All(ctx context.Context) ([]Agent, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptAgents.Select(ctx, db, "ORDER BY record_type, position, name")
}

func agentsFor(ctx context.Context, q database.Querier, kind string) ([]Agent, error) {
	return keptAgents.Select(ctx, q, "WHERE record_type = ? AND enabled = TRUE ORDER BY position, name", kind)
}

func findAgent(ctx context.Context, id string) (*Agent, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptAgents.Find(ctx, db, id)
}

func nameTaken(ctx context.Context, name, except string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[bool], "SELECT EXISTS(SELECT 1 FROM ai_agents WHERE name = ? AND id <> ?)", name, except)
	return found != nil && *found, err
}

func replaceAgent(ctx context.Context, tx *database.Tx, agent *Agent, changed string) error {
	conditions, err := optional(agent.Conditions)
	if err != nil {
		return err
	}
	success, err := optional(agent.Success)
	if err != nil {
		return err
	}
	tools, err := database.JSON(agent.Tools)
	if err != nil {
		return err
	}
	replaced, err := database.Exec(ctx, tx, `UPDATE ai_agents SET name = ?, record_type = ?, instructions = ?, conditions = ?, tools = ?, success_conditions = ?,
		requires_approval = ?, approval_scope = ?, max_steps = ?, tier = ?, position = ?, enabled = ?, version = version + 1 WHERE id = ? AND version = ?`,
		agent.Name, agent.Type, agent.Instructions, conditions, tools, success, agent.RequiresApproval, agent.ApprovalScope, agent.MaxSteps, agent.Tier,
		agent.Position, agent.Enabled, agent.ID, agent.Version)
	if err == nil && replaced == 0 {
		err = fault.New(fault.Conflict, codeChanged, changed)
	}
	return err
}

func optional(content any) (*string, error) {
	if content == nil {
		return nil, nil
	}
	written, err := database.JSON(content)
	return &written, err
}

func removeAgent(ctx context.Context, tx *database.Tx, id string) (bool, error) {
	removed, err := database.Exec(ctx, tx, "DELETE FROM ai_agents WHERE id = ?", id)
	return removed > 0, err
}

func keepRun(ctx context.Context, made *run) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return keptRuns.Insert(ctx, db, made)
}

func closeRun(ctx context.Context, tx *database.Tx, made *run) error {
	output, err := optional(made.Output)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE ai_agent_runs SET status = ?, output = ?, error = ?, finished_at = ? WHERE id = ?",
		made.Status, output, made.Error, made.FinishedAt, made.ID)
	return err
}

func findRun(ctx context.Context, id string) (*run, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptRuns.Find(ctx, db, id)
}

func lastRun(ctx context.Context, subject change.Ref) (*run, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptRuns.First(ctx, db, "WHERE record_type = ? AND record_id = ? ORDER BY started_at DESC LIMIT 1", subject.Type, subject.ID)
}

func autonomousRuns(ctx context.Context, q database.Querier, subject change.Ref) (int, error) {
	count, err := database.First(ctx, q, database.Value[int], "SELECT COUNT(*) FROM ai_agent_runs WHERE record_type = ? AND record_id = ? AND mode = 'autonomous'", subject.Type, subject.ID)
	if err != nil {
		return 0, err
	}
	return *count, nil
}

func keepStep(ctx context.Context, taken *step) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return keptSteps.Insert(ctx, db, taken)
}

func stepsOf(ctx context.Context, run string) ([]step, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptSteps.Select(ctx, db, "WHERE run_id = ? ORDER BY position", run)
}

func lastPosition(ctx context.Context, run string) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	position, err := database.First(ctx, db, database.Value[int], "SELECT COALESCE(MAX(position), 0) FROM ai_agent_run_steps WHERE run_id = ?", run)
	if err != nil {
		return 0, err
	}
	return *position, nil
}

func settleWaiting(ctx context.Context, run, status string) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "UPDATE ai_agent_run_steps SET status = ? WHERE run_id = ? AND status = ?", status, run, stepWaiting)
	return err
}

func holdRun(ctx context.Context, tx *database.Tx, run, action string, held *heldAction) error {
	written, err := database.JSON(held)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "UPDATE ai_agent_runs SET status = ?, pending_action_id = ?, pending_action = ? WHERE id = ?", runWaiting, action, written, run)
	return err
}

func claimHeld(ctx context.Context, action string) (claimed *run, held *heldAction, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, nil, err
	}
	return claimed, held, db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		claimed, err = keptRuns.First(ctx, tx, "WHERE pending_action_id = ? AND status = ? FOR UPDATE", action, runWaiting)
		if err != nil || claimed == nil {
			return err
		}
		stored, err := database.First(ctx, tx, func(row database.Row) (found database.Stored[*heldAction], err error) { return found, row.Scan(&found) },
			"SELECT pending_action FROM ai_agent_runs WHERE id = ?", claimed.ID)
		if err != nil {
			return err
		}
		held, claimed.Status = stored.Value, runRunning
		_, err = database.Exec(ctx, tx, "UPDATE ai_agent_runs SET status = ?, pending_action_id = NULL, pending_action = NULL WHERE id = ?", runRunning, claimed.ID)
		return err
	})
}

func keepWaits(ctx context.Context, made *run, awaited []awaitedDocument) error {
	if len(awaited) == 0 {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	statement := database.NewStatement("INSERT INTO ai_agent_waits (id, agent_id, record_type, record_id, awaited_record_type, awaited_record_id, document_type) VALUES ")
	for index, item := range awaited {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?, ?, ?, ?, ?)", clock.NewID(), made.Agent, made.Type, made.Record, item.Type, item.ID, item.Document)
	}
	_, err = database.Run(ctx, db, statement.Add(" ON DUPLICATE KEY UPDATE agent_id = VALUES(agent_id), created_at = CURRENT_TIMESTAMP(6)"))
	return err
}

func clearWaits(ctx context.Context, subject change.Ref) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "DELETE FROM ai_agent_waits WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID)
	return err
}

func takeWaits(ctx context.Context, tx *database.Tx, rest string, arguments ...any) ([]wait, error) {
	waits, err := keptWaits.Select(ctx, tx, rest+" FOR UPDATE", arguments...)
	if err != nil || len(waits) == 0 {
		return nil, err
	}
	ids := make([]string, len(waits))
	for index := range waits {
		ids[index] = waits[index].ID
	}
	_, err = database.Run(ctx, tx, database.NewStatement("DELETE FROM ai_agent_waits WHERE id IN ").AddList(ids))
	return waits, err
}

func waitsFor(ctx context.Context, tx *database.Tx, arrived *awaitedDocument) ([]wait, error) {
	return takeWaits(ctx, tx, "WHERE awaited_record_type = ? AND awaited_record_id = ? AND document_type = ?", arrived.Type, arrived.ID, arrived.Document)
}

func staleWaits(ctx context.Context, tx *database.Tx) ([]wait, error) {
	return takeWaits(ctx, tx, "WHERE created_at < NOW(6) - INTERVAL ? HOUR ORDER BY created_at LIMIT ?", waitHours, staleWaitsAtOnce)
}

func takeReplyWait(ctx context.Context, tx *database.Tx, run string) (bool, error) {
	taken, err := database.Exec(ctx, tx, `UPDATE ai_agent_runs SET output = JSON_SET(output, '$.outcome', ?) WHERE id = ? AND JSON_UNQUOTE(JSON_EXTRACT(output, '$.outcome')) = ?`,
		handoff, run, waitingReply)
	return taken > 0, err
}

func forget(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM ai_agent_runs WHERE record_type = ? AND record_id = ?", subject.Type, subject.ID); err != nil {
		return err
	}
	_, err := database.Exec(ctx, tx, "DELETE FROM ai_agent_waits WHERE (record_type = ? AND record_id = ?) OR (awaited_record_type = ? AND awaited_record_id = ?)",
		subject.Type, subject.ID, subject.Type, subject.ID)
	return err
}

func handedOff(ctx context.Context, since time.Time, limit int) ([]run, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return keptRuns.Select(ctx, db, "WHERE started_at >= ? AND JSON_UNQUOTE(JSON_EXTRACT(output, '$.outcome')) = 'handoff' ORDER BY started_at DESC LIMIT ?", since, limit)
}
