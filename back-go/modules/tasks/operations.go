package tasks

import (
	"context"
	"crypto/sha256"
	"strings"
	"time"

	"github.com/google/uuid"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/field"
	"aphel/files"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
	"aphel/worktime"
)

func saved(ctx context.Context, id string, err error) (record.Values, error) {
	if err != nil {
		return nil, err
	}
	items, err := show(ctx, entity, []string{id})
	if err == nil && len(items) == 0 {
		err = missing()
	}
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

func create(ctx context.Context, input *records.Input) (record.Values, error) {
	id, err := records.Create(ctx, entity, input)
	return saved(ctx, id, err)
}

func update(ctx context.Context, id string, input *records.Input) (record.Values, error) {
	err := records.Update(ctx, entity, id, input)
	return saved(ctx, strings.ToLower(id), err)
}

func act(ctx context.Context, id string, wanted action) (record.Values, error) {
	return update(ctx, id, &records.Input{Values: record.Values{}, Custom: record.Values{}, Extra: &details{action: wanted}})
}

func get(ctx context.Context, written string) (record.Values, error) {
	if err := access.Require(ctx, crm.ReadTasks); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing()
	}
	item, err := records.Load(ctx, entity, id)
	if err == nil && item == nil {
		err = missing()
	}
	return item, err
}

type writer struct{}

func (writer) Create(ctx context.Context, draft *tasks.Draft) (string, error) {
	return records.Create(ctx, entity, inputOf(draft))
}

func (writer) Types(ctx context.Context, withInactive bool) ([]tasks.Type, error) {
	found, err := listTypes(ctx, withInactive)
	shared := make([]tasks.Type, len(found))
	for index := range found {
		shared[index] = found[index].shared()
	}
	return shared, err
}

type meetings struct{}

func (meetings) Schedule(ctx context.Context, tx *database.Tx, meeting *tasks.Meeting) (string, error) {
	due, minutes := clock.Text(meeting.StartsAt), int64(meeting.Minutes)
	input := inputOf(&tasks.Draft{NewTask: tasks.NewTask{
		Title: meeting.Title, TypeID: meeting.TypeID, DueAt: &due, OwnerID: &meeting.OwnerID, Description: meeting.Description, DurationMinutes: &minutes,
		RecordType: &meeting.Record.Type, RecordID: &meeting.Record.ID,
	}})
	input.Extra.(*details).trusted = true
	write, err := records.CreateIn(ctx, tx, entity, input)
	if err != nil {
		return "", err
	}
	return write.Record.ID, nil
}

func (meetings) Move(ctx context.Context, tx *database.Tx, id string, startsAt time.Time, minutes int) error {
	return records.UpdateIn(ctx, tx, entity, id, record.Values{dueField: clock.Text(startsAt), durationField: int64(minutes)})
}

func (meetings) Cancel(ctx context.Context, tx *database.Tx, id string) error {
	return records.UpdateIn(ctx, tx, entity, id, record.Values{statusField: string(canceled)})
}

func (meetings) Busy(ctx context.Context, ownerID string, from, to time.Time, except string) ([]worktime.Span, error) {
	return busySpans(ctx, ownerID, from, to, except)
}

type transactions struct{}

func (transactions) TypeForCreation(ctx context.Context, key string) (*tasks.Type, error) {
	if err := access.Require(ctx, crm.CreateTasks); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findTypes(ctx, db, false)
	for index := range found {
		if found[index].Key == key {
			shared := found[index].shared()
			return &shared, nil
		}
	}
	return nil, err
}

func (transactions) CreateCompleted(ctx context.Context, tx *database.Tx, draft *tasks.Draft) (string, error) {
	finished := *draft
	state := string(done)
	finished.Status = &state
	input := inputOf(&finished)
	input.Extra.(*details).reminder = payload.Optional[int64]{Set: true}
	write, err := records.CreateIn(ctx, tx, entity, input)
	if err != nil {
		return "", err
	}
	return write.Record.ID, nil
}

func (transactions) Linked(ctx context.Context, written string) (*change.Ref, error) {
	if err := access.Require(ctx, crm.ReadTasks); err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, missing()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := records.Reachable(ctx, db, entity, crm.ReadTasks, id, "")
	if err == nil && !visible {
		err = missing()
	}
	if err != nil {
		return nil, err
	}
	return linkedRecord(ctx, db, id)
}

func (transactions) Show(ctx context.Context, id string) (record.Values, error) { return get(ctx, id) }

type reports struct{}

func (reports) Page(ctx context.Context, wanted *tasks.ReportQuery) (*tasks.ReportPage, error) {
	from, to := field.MomentText(wanted.From), field.MomentText(wanted.To)
	conditions := []query.Filter{*query.Or(
		*query.And(*query.Where(completedField, "gte", from), *query.Where(completedField, "lt", to)),
		*query.And(*query.Where(completedField, "is_empty", nil), *query.Where("created_at", "gte", from), *query.Where("created_at", "lt", to)),
	)}
	if wanted.OwnerID != nil {
		conditions = append(conditions, *query.Where(ownerField, "eq", *wanted.OwnerID))
	}
	plan, err := query.Prepare(ctx, entity, &query.Query{Filter: query.And(conditions...), Sort: query.ParseSort("id"), Archived: query.WithArchived, Limit: mostInCalendar})
	if err != nil {
		return nil, err
	}
	if wanted.After != "" {
		plan.Filter = append(plan.Filter, query.Matching("{record}.id > ?", wanted.After))
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	ids, _, err := plan.Run(ctx, db)
	page := &tasks.ReportPage{More: len(ids) == mostInCalendar}
	if err != nil || len(ids) == 0 {
		return page, err
	}
	page.After = ids[len(ids)-1]
	visible, _, err := visibility(ctx)
	if err != nil {
		return nil, err
	}
	owners, err := ownersOf(ctx, ids)
	for _, id := range ids {
		subject := tasks.ReportSubject{ID: id}
		if visible(ownerField) {
			subject.User = owners[id]
		}
		page.Rows = append(page.Rows, subject)
	}
	return page, err
}

func automaticID(runID, stepID string) (string, error) {
	run, err := uuid.Parse(runID)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte("automation:create_task:" + run.String() + ":" + stepID))
	var id uuid.UUID
	copy(id[:6], run[:6])
	copy(id[6:], digest[:10])
	id[6], id[8] = id[6]&0x0f|0x70, id[8]&0x3f|0x80
	return id.String(), nil
}

func createOnce(ctx context.Context, step *automation.Step, input *records.Input) (string, error) {
	id, err := automaticID(step.RunID, step.ID)
	if err != nil {
		return "", err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	applied, err := db.Applied(ctx, id)
	if err != nil || applied {
		return id, err
	}
	input.ID = id
	if _, err = records.Create(database.Once(ctx, id), entity, input); err == nil {
		return id, nil
	}
	if applied, failure := db.Applied(ctx, id); failure == nil && applied {
		return id, nil
	}
	return "", err
}

var typeReference = &module.Reference{Kind: tasks.ActivityType, Exists: func(ctx context.Context, id string) (bool, error) {
	_, err := getType(ctx, id)
	return module.Exists(err)
}}

func shape(kind, format string) map[string]any {
	described := map[string]any{"type": kind}
	if format != "" {
		described["format"] = format
	}
	return described
}

var anyObject = map[string]any{"type": "object"}

var operations = []any{
	module.Handle(tasks.CompleteTask, module.Spec{Description: "Mark an open activity as done now: { id }", Effect: module.Writes, Durable: true},
		func(ctx context.Context, input tasks.Created) (any, error) { return act(ctx, input.ID, completing) }),
	module.Handle(tasks.CreateTask, module.Spec{
		Description: "Create a task: { title, activity_type_id?, due_at?, owner_id?, record_type?, record_id?, description?, duration_minutes? } -> { id }; without a type it is a plain task",
		Labels:      field.Localized("Create a task", "Criar tarefa"), Effect: module.Writes, AI: true, Output: anyObject,
		Input: map[string]any{
			"type": "object", "required": []string{titleField}, "additionalProperties": false,
			"properties": map[string]any{
				titleField:       map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
				typeField:        map[string]any{"type": "string", "format": "uuid", "description": "From tasks.types; leave out for a plain task"},
				dueField:         shape("string", "date-time"),
				ownerField:       shape("string", "uuid"),
				recordTypeField:  shape("string", ""),
				recordIDField:    shape("string", "uuid"),
				descriptionField: shape("string", ""),
			},
		},
	}, func(ctx context.Context, input tasks.NewTask) (tasks.Created, error) {
		id, err := writer{}.Create(ctx, &tasks.Draft{NewTask: input})
		return tasks.Created{ID: id}, err
	}),
	module.Handle(tasks.ListTypes, module.Spec{
		Description: "Active task types: {} -> { items: [{ id, key, name }] }", Labels: field.Localized("Task types", "Tipos de tarefa"), Effect: module.Reads, AI: true, Output: anyObject,
		Input: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
	}, func(ctx context.Context, _ struct{}) (tasks.TypeNames, error) {
		found, err := listTypes(ctx, false)
		named := tasks.TypeNames{Items: make([]tasks.TypeName, len(found))}
		for index := range found {
			named.Items[index] = tasks.TypeName{ID: found[index].ID, Key: found[index].Key, Name: found[index].Name}
		}
		return named, err
	}),
}

func parentRef(kind, id string) *change.Ref {
	subject, err := files.ParseRecord(kind, id)
	if err != nil {
		return nil
	}
	return &subject
}

func remove(ctx context.Context, id string) error { return records.Delete(ctx, entity, id) }
