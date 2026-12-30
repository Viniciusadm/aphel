package automations

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/modules/automations/flow"
	"aphel/table"
	"aphel/tenant"
)

type run struct {
	ID           string             `db:"id,key" json:"id"`
	AutomationID string             `db:"automation_id,fixed" json:"automation_id"`
	Version      int                `db:"version,fixed" json:"version"`
	TriggerKey   string             `db:"trigger_key,fixed" json:"-"`
	EventID      *string            `db:"trigger_event_id,fixed" json:"trigger_event_id"`
	Trigger      string             `db:"trigger_type,fixed" json:"trigger_type"`
	RecordType   string             `db:"record_type,fixed" json:"record_type"`
	RecordID     string             `db:"record_id,fixed" json:"record_id"`
	Status       RunStatus          `db:"status" json:"status"`
	Depth        int                `db:"depth,fixed" json:"depth"`
	Chain        []string           `db:"chain,fixed" json:"chain"`
	Reason       *Reason            `db:"reason" json:"reason"`
	Error        *string            `db:"error" json:"error"`
	Attempts     int                `db:"attempts" json:"attempts"`
	StartedAt    clock.Moment       `db:"started_at,fixed" json:"started_at"`
	FinishedAt   *clock.Moment      `db:"finished_at" json:"finished_at"`
	ResumeAt     *clock.Moment      `db:"resume_at" json:"resume_at"`
	WaitingStep  *string            `db:"waiting_step_id" json:"waiting_step_id"`
	Moment       *automation.Moment `db:"trigger_context,fixed" json:"-"`
}

type runStep struct {
	id         string
	StepID     string       `json:"step_id"`
	Position   int          `json:"position"`
	Kind       flow.Kind    `json:"kind"`
	Action     *string      `json:"action"`
	Input      any          `json:"input"`
	Condition  *bool        `json:"condition_result"`
	Next       *string      `json:"next_step_id"`
	Output     any          `json:"output"`
	Status     stepStatus   `json:"status"`
	Error      *string      `json:"error"`
	StartedAt  clock.Moment `json:"started_at"`
	DurationMS int64        `json:"duration_ms"`
}

type runQuery struct {
	Status   *RunStatus `query:"status"`
	RecordID *string    `query:"record_id"`
}

var runRows = table.New[run]("automation_runs")

func insertRun(ctx context.Context, added *run) (existing *run, err error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	if err := runRows.Insert(ctx, db, added); !database.Duplicated(err) {
		return nil, err
	}
	existing, err = findRunBy(ctx, added.AutomationID, added.TriggerKey)
	if err == nil && existing == nil {
		err = fault.New(fault.Internal, "", "automation run vanished after a duplicate insert")
	}
	return existing, err
}

func findRun(ctx context.Context, id string) (*run, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return runRows.Find(ctx, db, id)
}

func findRunBy(ctx context.Context, automationID, key string) (*run, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return runRows.First(ctx, db, "WHERE automation_id = ? AND trigger_key = ?", automationID, key)
}

func (r *run) save(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return runRows.Update(ctx, db, r)
}

func optionalJSON(value any) (*string, error) {
	if value == nil {
		return nil, nil
	}
	return database.OptionalJSON(&value)
}

func (r *run) record(ctx context.Context, step *runStep) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	input, err := optionalJSON(step.Input)
	if err != nil {
		return err
	}
	output, err := optionalJSON(step.Output)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, "INSERT INTO automation_run_steps (id, run_id, position, step_id, kind, action, input, condition_result, next_step_id, output, status, error, started_at, duration_ms) "+
		"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE position = VALUES(position), input = VALUES(input), "+
		"condition_result = VALUES(condition_result), next_step_id = VALUES(next_step_id), output = VALUES(output), status = VALUES(status), "+
		"error = VALUES(error), started_at = VALUES(started_at), duration_ms = VALUES(duration_ms)",
		step.id, r.ID, step.Position, step.StepID, step.Kind, step.Action, input, step.Condition, step.Next, output, step.Status, step.Error, step.StartedAt, step.DurationMS)
	return err
}

func stepsOf(ctx context.Context, runID string) ([]runStep, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found runStep, err error) {
		var input, output database.Stored[any]
		err = row.Scan(&found.id, &found.Position, &found.StepID, &found.Kind, &found.Action, &input, &found.Condition, &found.Next, &output,
			&found.Status, &found.Error, &found.StartedAt, &found.DurationMS)
		found.Input, found.Output = input.Value, output.Value
		return found, err
	}, "SELECT id, position, step_id, kind, action, input, condition_result, next_step_id, output, status, error, started_at, duration_ms "+
		"FROM automation_run_steps WHERE run_id = ? ORDER BY position, started_at", runID)
}

func runPage(ctx context.Context, automationID string, wanted runQuery, recordID string, page httpapi.Page) ([]run, int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	chosen := func(text string) *database.Statement {
		s := database.NewStatement(text+" WHERE automation_id = ?", automationID)
		if wanted.Status != nil {
			s.Add(" AND status = ?", *wanted.Status)
		}
		if recordID != "" {
			s.Add(" AND record_id = ?", recordID)
		}
		return s
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], chosen("SELECT COUNT(*) FROM automation_runs"))
	if err != nil || total == nil || *total == 0 {
		return nil, 0, err
	}
	found, err := runRows.Where(ctx, db, chosen("").Add(" ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?", page.Size, page.Offset()))
	return found, *total, err
}

func countRecent(ctx context.Context, r *run, since time.Time) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.First(ctx, db, database.Value[int], "SELECT COUNT(*) FROM automation_runs WHERE automation_id = ? AND record_id = ? "+
		"AND started_at >= ? AND status <> 'skipped'", r.AutomationID, r.RecordID, since)
	if err != nil || total == nil {
		return 0, err
	}
	return *total, nil
}

func recentlySkipped(ctx context.Context, r *run, reason Reason, since time.Time) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	found, err := database.First(ctx, db, database.Value[int], "SELECT 1 FROM automation_runs WHERE automation_id = ? AND status = 'skipped' "+
		"AND reason = ? AND started_at >= ? AND id <> ? LIMIT 1", r.AutomationID, reason, since, r.ID)
	return found != nil, err
}

func statsOf(ctx context.Context, ids []string, since time.Time) (map[string]stats, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known := map[string]stats{}
	_, err = database.Select(ctx, db, func(row database.Row) (struct{}, error) {
		var id string
		var last *time.Time
		var found stats
		err := row.Scan(&id, &last, &found.Runs, &found.Failed, &found.Waiting)
		found.LastRunAt = clock.OptionalText(last)
		known[id] = found
		return struct{}{}, err
	}, database.NewStatement("SELECT automation_id, MAX(started_at), CAST(COALESCE(SUM(started_at >= ?), 0) AS SIGNED), "+
		"CAST(COALESCE(SUM(status = 'failed' AND started_at >= ?), 0) AS SIGNED), CAST(COALESCE(SUM(status = 'waiting'), 0) AS SIGNED) "+
		"FROM automation_runs WHERE automation_id IN ", since, since).AddList(ids).Add(" GROUP BY automation_id"))
	return known, err
}
