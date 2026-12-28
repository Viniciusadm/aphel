package agents

import (
	"context"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/organization"
	"aphel/payload"
	"aphel/records"
	"aphel/tenant"
	"aphel/text"
)

const (
	runRunning = "running"
	runDone    = "done"
	runFailed  = "failed"
	runWaiting = "waiting"

	stepModel    = "model"
	stepTool     = "tool"
	stepDone     = "done"
	stepFailed   = "failed"
	stepRefused  = "refused"
	stepWaiting  = "waiting"
	stepApproved = "approved"

	resolved     = "resolved"
	handoff      = "handoff"
	waitingReply = "waiting_reply"

	codeNoRun    = "ai_agents_run_not_found"
	longestError = 1_000
)

type run struct {
	ID          string       `db:"id,key"`
	Agent       string       `db:"agent_id"`
	AgentName   string       `db:"agent_name"`
	Type        string       `db:"record_type"`
	Record      string       `db:"record_id"`
	Mode        string       `db:"mode"`
	Status      string       `db:"status"`
	RequestedBy *string      `db:"requested_by"`
	Output      any          `db:"output"`
	Error       *string      `db:"error"`
	StartedAt   clock.Exact  `db:"started_at"`
	FinishedAt  *clock.Exact `db:"finished_at"`
}

func (r *run) subject() change.Ref { return change.Ref{Type: r.Type, ID: r.Record} }

func (r *run) outcome() string {
	output, _ := r.Output.(map[string]any)
	outcome, _ := output["outcome"].(string)
	return outcome
}

type step struct {
	ID        string      `db:"id,key" json:"-"`
	Run       string      `db:"run_id" json:"-"`
	Position  int         `db:"position" json:"position"`
	Kind      string      `db:"kind" json:"kind"`
	Tool      *string     `db:"tool" json:"tool"`
	Label     *string     `json:"tool_label"`
	Input     any         `db:"input" json:"input"`
	Output    any         `db:"output" json:"output"`
	Status    string      `db:"status" json:"status"`
	Error     *string     `db:"error" json:"error"`
	Model     *string     `db:"model" json:"model"`
	Call      *string     `db:"call_id" json:"call_id"`
	StartedAt clock.Exact `db:"started_at" json:"started_at"`
	Duration  int64       `db:"duration_ms" json:"duration_ms"`
}

type missingItem struct {
	Item     string `json:"item"`
	Question string `json:"question"`
}

type nextStep struct {
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

type copilotOutput struct {
	Summary string        `json:"summary"`
	Reply   string        `json:"reply"`
	Missing []missingItem `json:"missing_information"`
	Next    []nextStep    `json:"next_steps"`
}

type autonomousOutput struct {
	Outcome string `json:"outcome"`
	Summary string `json:"summary"`
	Note    string `json:"note"`
}

type runAnswer struct {
	ID          string            `json:"id"`
	Agent       string            `json:"agent_id"`
	AgentName   string            `json:"agent_name"`
	Type        string            `json:"record_type"`
	Record      string            `json:"record_id"`
	Mode        string            `json:"mode"`
	Status      string            `json:"status"`
	RequestedBy *string           `json:"requested_by"`
	Output      *copilotOutput    `json:"output"`
	Result      *autonomousOutput `json:"result"`
	Error       *string           `json:"error"`
	StartedAt   clock.Exact       `json:"started_at"`
	FinishedAt  *clock.Exact      `json:"finished_at"`
	Steps       []step            `json:"steps"`
}

func newRun(agent *Agent, subject change.Ref, mode string, requestedBy *string) *run {
	return &run{
		ID: clock.NewID(), Agent: agent.ID, AgentName: agent.Name, Type: subject.Type, Record: subject.ID, Mode: mode,
		Status: runRunning, RequestedBy: requestedBy, StartedAt: clock.ExactAt(clock.Now()),
	}
}

func requester(ctx context.Context) (*string, error) {
	scope, err := access.From(ctx)
	if err != nil || scope.IsSystem() {
		return nil, err
	}
	return &scope.UserID, nil
}

func shaped[T any](output any) *T {
	if output == nil {
		return nil
	}
	shape := new(T)
	if payload.Convert(output, shape) != nil {
		return nil
	}
	return shape
}

func (r *run) answer(ctx context.Context) (*runAnswer, error) {
	steps, err := stepsOf(ctx, r.ID)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	declared, err := module.Extensions[*module.OperationEntry](ctx)
	if err != nil {
		return nil, err
	}
	if steps == nil {
		steps = []step{}
	}
	for index := range steps {
		if taken := &steps[index]; taken.Tool != nil {
			label := toolLabel(ai.Toolbox(declared).Find(*taken.Tool), *taken.Tool, profile.Locale)
			taken.Label = &label
		}
	}
	return &runAnswer{
		ID: r.ID, Agent: r.Agent, AgentName: r.AgentName, Type: r.Type, Record: r.Record, Mode: r.Mode, Status: r.Status, RequestedBy: r.RequestedBy,
		Output: shaped[copilotOutput](r.Output), Result: shaped[autonomousOutput](r.Output), Error: r.Error, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, Steps: steps,
	}, nil
}

func showRun(ctx context.Context, written string) (*runAnswer, error) {
	missing := fault.New(fault.NotFound, codeNoRun, "copilot run not found")
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing
	}
	found, err := findRun(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missing
	}
	if _, err := records.Accessible(ctx, found.Type, found.Record, records.Reading); err != nil {
		return nil, missing
	}
	return found.answer(ctx)
}

func (r *run) finish(ctx context.Context, steps int, output any, failure error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	now := clock.ExactAt(clock.Now())
	r.FinishedAt = &now
	if failure == nil {
		r.Status = runDone
		if r.Output, err = plain(output); err != nil {
			return err
		}
	} else {
		message := text.Truncate(fault.From(failure).Error(), longestError)
		r.Status, r.Error = runFailed, &message
	}
	outcome, _ := r.Output.(map[string]any)
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := closeRun(ctx, tx, r); err != nil {
			return err
		}
		subject := r.subject()
		return change.Record(ctx, tx, change.Mutation{Record: &subject, Type: "ai_agents.run_finished", Payload: map[string]any{
			"run_id": r.ID, "agent_id": r.Agent, "mode": r.Mode, "status": r.Status, "outcome": outcome["outcome"], "steps": steps,
		}})
	})
}

func plain(value any) (found any, err error) {
	return found, payload.Convert(value, &found)
}

type Handoff struct {
	Subject change.Ref
	Agent   string
	Text    string
	At      clock.Exact
}

func Handoffs(ctx context.Context, since time.Time, limit int) ([]Handoff, error) {
	runs, err := handedOff(ctx, since, limit)
	if err != nil {
		return nil, err
	}
	found := make([]Handoff, len(runs))
	for index := range runs {
		output, _ := runs[index].Output.(map[string]any)
		found[index] = Handoff{runs[index].subject(), runs[index].AgentName, firstWritten(output, "note", "summary"), runs[index].StartedAt}
	}
	return found, nil
}

func firstWritten(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if written, _ := values[key].(string); strings.TrimSpace(written) != "" {
			return strings.TrimSpace(written)
		}
	}
	return ""
}
