package automations

import (
	"context"
	"encoding/json"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/modules/automations/flow"
	"aphel/payload"
	"aphel/query"
	"aphel/records"
)

const (
	codeRunNotFound = "automation_run_not_found"
	codeNotManual   = "automation_not_manual"
	codeNotActive   = "automation_not_active"
	userActor       = "user"
)

type dryRunRequest struct {
	RecordID string         `json:"record_id"`
	UseDraft bool           `json:"use_draft,default"`
	Changed  []string       `json:"changed_fields,default"`
	Previous map[string]any `json:"previous,default"`
}

type runRequest struct {
	RecordID string `json:"record_id"`
}

type dryRun struct {
	Version    *int      `json:"version"`
	RecordType string    `json:"record_type"`
	RecordID   string    `json:"record_id"`
	Available  bool      `json:"record_available"`
	Outcome    string    `json:"outcome"`
	Error      *string   `json:"error"`
	Steps      []runStep `json:"steps"`
}

type runDetails struct {
	run
	Steps []runStep `json:"steps"`
}

func loadRecord(ctx context.Context, subject change.Ref) (map[string]any, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity := registry.Find(subject.Type)
	if entity == nil {
		return nil, nil
	}
	found, err := records.Load(ctx, entity, subject.ID)
	if fault.Forbids(err) || records.IsMissing(entity, err) {
		return nil, nil
	}
	if err != nil || found == nil {
		return nil, err
	}
	var plain map[string]any
	return plain, payload.Convert(found, &plain)
}

func newEngine(ctx context.Context, subject *Automation, runID string, depth int, record change.Ref, moment *automation.Moment) (*engine, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	e := &engine{automationID: subject.ID, runID: runID, record: record}
	if e.entity, err = registry.Require(record.Type); err != nil {
		return nil, err
	}
	if e.scope, err = access.From(ctx); err != nil {
		return nil, err
	}
	if e.fields, err = fields.Visible(ctx, e.entity); err != nil {
		return nil, err
	}
	if e.data, err = loadRecord(ctx, record); err != nil {
		return nil, err
	}
	if e.available = e.data != nil; !e.available {
		e.data = map[string]any{"id": record.ID}
	}
	if e.actions, err = automation.Actions(ctx); err != nil {
		return nil, err
	}
	e.values = flow.Scope{
		Record: e.data, Automation: map[string]any{"id": subject.ID, "key": subject.Key, "name": subject.Name},
		Run: map[string]any{"id": runID, "depth": int64(depth)}, Now: clock.Now(), Sensitive: map[string]bool{},
	}
	for index := range e.fields.Fields {
		if known := &e.fields.Fields[index]; known.Active && known.Sensitive {
			e.values.Sensitive[known.Key] = true
		}
	}
	if e.values.Zone, err = query.Zone(ctx); err != nil {
		return nil, err
	}
	return e, payload.Convert(moment.Shown(), &e.values.Trigger)
}

func byPerson(ctx context.Context, trigger string) (*automation.Moment, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	now, actor := clock.Now(), userActor
	return &automation.Moment{Trigger: trigger, OccurredAt: &now, ActorType: &actor, ActorID: &scope.UserID, Payload: json.RawMessage("null")}, nil
}

func recordOf(kind, written, refused string) (change.Ref, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return change.Ref{}, fault.Field(refused, "record_id", "must be a UUID")
	}
	return change.Ref{Type: kind, ID: id}, nil
}

func tryOut(ctx context.Context, id string, request dryRunRequest) (*dryRun, error) {
	subject, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	definition, trigger := &subject.Definition, subject.Trigger.Type
	shown := &dryRun{RecordType: subject.RecordType, Outcome: "completed"}
	if !request.UseDraft && subject.Version > 0 {
		live, err := findVersion(ctx, subject.ID, subject.Version)
		if err != nil {
			return nil, err
		}
		if live == nil {
			return nil, missing()
		}
		definition, trigger, shown.Version = &live.Definition, live.Trigger.Type, &live.Number
	}
	record, err := recordOf(subject.RecordType, request.RecordID, "invalid dry run")
	if err != nil {
		return nil, err
	}
	moment, err := byPerson(ctx, trigger)
	if err != nil {
		return nil, err
	}
	moment.Changed, moment.Previous = request.Changed, request.Previous
	e, err := newEngine(ctx, subject, clock.NewID(), 0, record, moment)
	if err != nil {
		return nil, err
	}
	e.definition, e.dry = definition, true
	result, steps, err := e.run(ctx)
	if err != nil {
		return nil, err
	}
	shown.RecordID, shown.Available, shown.Steps = record.ID, e.available, steps
	switch {
	case result.failed:
		shown.Outcome, shown.Error = "failed", &result.failure
	case result.resumeAt != nil:
		shown.Outcome = "waiting"
	}
	return shown, nil
}

func runNow(ctx context.Context, id, recordID string) (*run, error) {
	subject, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	if subject.Version == 0 {
		return nil, fault.New(fault.Conflict, codeNotPublished, "publish the automation before running it")
	}
	if subject.Status != active {
		return nil, fault.New(fault.Conflict, codeNotActive, "activate the automation before running it")
	}
	live, err := findVersion(ctx, subject.ID, subject.Version)
	if err != nil {
		return nil, err
	}
	if live == nil {
		return nil, missing()
	}
	if live.Trigger.Type != automation.Manual {
		return nil, fault.New(fault.Conflict, codeNotManual, "only automations with the manual trigger can be run on demand; use the dry run to test the others")
	}
	record, err := recordOf(subject.RecordType, recordID, "invalid run")
	if err != nil {
		return nil, err
	}
	if found, err := loadRecord(ctx, record); err != nil {
		return nil, err
	} else if found == nil {
		return nil, fault.Field("invalid run", "record_id", "record was not found")
	}
	moment, err := byPerson(ctx, automation.Manual)
	if err != nil {
		return nil, err
	}
	started, _, err := start(ctx, live, "manual:"+clock.NewID(), record, moment)
	return started, err
}

func runsOf(ctx context.Context, id string, wanted runQuery, page httpapi.Page) ([]run, int, error) {
	recordID := httpapi.Trimmed(wanted.RecordID)
	if recordID != "" {
		parsed, valid := clock.ParseID(recordID)
		if !valid {
			return nil, 0, fault.Field("invalid query", "record_id", "must be a UUID")
		}
		recordID = parsed
	}
	subject, err := get(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	return runPage(ctx, subject.ID, wanted, recordID, page)
}

func detailsOf(ctx context.Context, id, written string) (*runDetails, error) {
	subject, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	unknown := fault.New(fault.NotFound, codeRunNotFound, "automation run not found")
	runID, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, unknown
	}
	found, err := findRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if found == nil || found.AutomationID != subject.ID {
		return nil, unknown
	}
	steps, err := stepsOf(ctx, found.ID)
	return &runDetails{*found, append([]runStep{}, steps...)}, err
}
