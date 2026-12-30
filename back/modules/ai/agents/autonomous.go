package agents

import (
	"context"
	"fmt"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	contract "aphel/contracts/agents"
	"aphel/database"
	"aphel/jobs"
	"aphel/record"
	"aphel/tenant"
)

const (
	StartJob     = "ai_agents.autonomous_start"
	FollowUpJob  = "ai_agents.autonomous_follow_up"
	WaitSweepJob = "ai_agents.wait_sweep"

	startDelay  = 30 * time.Second
	busyDelay   = 5 * time.Minute
	busyRetries = 288
	waitHours   = 24

	documentArrived = "document_arrived"
	documentMissing = "document_not_arrived"
	taught          = "taught"
	replied         = "requester_replied"
)

type startPayload struct {
	Type   string `json:"record_type"`
	Record string `json:"record_id"`
}

type followUpPayload struct {
	Type     string `json:"record_type"`
	Record   string `json:"record_id"`
	Agent    string `json:"agent_id"`
	Document any    `json:"document"`
	Event    string `json:"event,default"`
	Retries  uint32 `json:"retries,default"`
}

func (p *followUpPayload) Defaults() { p.Event = documentArrived }

type wait struct {
	ID       string `db:"id,key"`
	Agent    string `db:"agent_id"`
	Type     string `db:"record_type"`
	Record   string `db:"record_id"`
	Awaited  string `db:"awaited_record_type"`
	AwaitsID string `db:"awaited_record_id"`
	Document string `db:"document_type"`
}

func afterSave(ctx context.Context, tx *database.Tx, saved *record.Write) error {
	scope, err := access.From(ctx)
	if err != nil || scope.Service != nil && scope.Service.Kind == contract.ActorKind {
		return err
	}
	found, err := agentsFor(ctx, tx, saved.Entity.Type)
	if err != nil || len(found) == 0 {
		return err
	}
	if ran, err := autonomousRuns(ctx, tx, saved.Record); err != nil || ran > 0 {
		return err
	}
	mode, err := modeOf(ctx, saved.Entity.Type, saved.Values)
	if err != nil || mode != contract.Autonomous {
		return err
	}
	runAt := clock.Now().Add(startDelay)
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{
		Kind: StartJob, Payload: startPayload{saved.Record.Type, saved.Record.ID}, RunAt: &runAt, UniqueKey: StartJob + ":" + saved.Record.Type + ":" + saved.Record.ID,
	})
	return err
}

func Start(ctx context.Context, job jobs.Reserved) error {
	var wanted startPayload
	if err := job.Read(&wanted); err != nil {
		return err
	}
	return start(ctx, change.Ref{Type: wanted.Type, ID: wanted.Record})
}

func ranAlone(ctx context.Context, subject change.Ref) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	return autonomousRuns(ctx, db, subject)
}

func start(ctx context.Context, subject change.Ref) error {
	if ran, err := ranAlone(ctx, subject); err != nil || ran > 0 {
		return err
	}
	found, err := workers(ctx, subject)
	if err != nil || len(found) == 0 {
		return err
	}
	return launch(ctx, subject, &found[0], nil)
}

func workers(ctx context.Context, subject change.Ref) ([]Agent, error) {
	values, err := valuesOf(ctx, subject)
	if err != nil || values == nil {
		return nil, err
	}
	mode, err := modeOf(ctx, subject.Type, values)
	if err != nil || mode != contract.Autonomous || !routed(ctx, AutonomousTask) {
		return nil, err
	}
	return matching(ctx, subject.Type, values)
}

func working(ctx context.Context, agent *Agent) context.Context {
	return access.With(ctx, access.System().ActingAs(contract.ActorKind, agent.ID))
}

func launch(ctx context.Context, subject change.Ref, agent *Agent, findings []finding) error {
	made := newRun(agent, subject, string(contract.Autonomous), nil)
	if err := keepRun(ctx, made); err != nil {
		return err
	}
	w := &worker{run: made, agent: agent, task: AutonomousTask}
	return w.drive(working(ctx, agent), &progress{findings: findings, rounds: agent.MaxSteps}, nil)
}

func (p *followUpPayload) enqueue(ctx context.Context, tx *database.Tx, delay time.Duration) error {
	runAt := clock.Now().Add(delay)
	_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: FollowUpJob, Payload: p, RunAt: &runAt})
	return err
}

func FollowUp(ctx context.Context, job jobs.Reserved) error {
	var wanted followUpPayload
	if err := job.Read(&wanted); err != nil {
		return err
	}
	subject := change.Ref{Type: wanted.Type, ID: wanted.Record}
	last, err := lastRun(ctx, subject)
	if err != nil {
		return err
	}
	if last != nil && last.outcome() == resolved {
		return nil
	}
	if last != nil && (last.Status == runRunning || last.Status == runWaiting) {
		return wanted.retry(ctx)
	}
	found, err := workers(ctx, subject)
	if err != nil || len(found) == 0 {
		return err
	}
	agent := &found[0]
	for index := range found {
		if found[index].ID == wanted.Agent {
			agent = &found[index]
			break
		}
	}
	return launch(ctx, subject, agent, []finding{{"event": wanted.Event, "detail": eventDetail(wanted.Event), "document": wanted.Document}})
}

func (p *followUpPayload) retry(ctx context.Context) error {
	if p.Retries >= busyRetries {
		return nil
	}
	p.Retries++
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return p.enqueue(ctx, tx, busyDelay) })
}

func eventDetail(event string) string {
	switch event {
	case taught:
		return "A person on the team has just taught the system what was missing for this record's request: a service and, often, a knowledge base article. " +
			"Nothing from your earlier runs is in tool_findings: look up the record's state and search the knowledge base again, " +
			"then continue the request as your instructions say, answering the client when you now have what you need."
	case replied:
		return "The requester has just answered what you asked them in an earlier run on this record; their answer is in the record's conversation. " +
			"Continue the request as your instructions say, with everything they have said so far, and do not ask again for what they already answered. " +
			"Nothing from your earlier runs is in tool_findings, so look up the record's state again before acting."
	case documentMissing:
		return fmt.Sprintf("A document you were waiting for in an earlier run on this record did not reach the library within %d hours. "+
			"Do not write to the client about it: look up the record's state, add a note for the team saying the document did not arrive, "+
			"and leave the record with the team.", waitHours)
	}
	return "A document you were waiting for in an earlier run on this record has just been stored in the library. " +
		"Continue the record's request with it, as your instructions say for a document that is found; " +
		"nothing from your earlier runs is in tool_findings, so look up the record's state again before acting."
}

func SweepWaits(ctx context.Context, _ jobs.Reserved) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		stale, err := staleWaits(ctx, tx)
		if err != nil {
			return err
		}
		for _, waited := range stale {
			missing := map[string]any{"record_type": waited.Awaited, "record_id": waited.AwaitsID, "document_type": waited.Document}
			if err := waited.followUp(documentMissing, missing).enqueue(ctx, tx, 0); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *wait) followUp(event string, document any) *followUpPayload {
	return &followUpPayload{Type: w.Type, Record: w.Record, Agent: w.Agent, Document: document, Event: event}
}
