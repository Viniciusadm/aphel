package reminders

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/reminders"
	"aphel/contracts/timeline"
	"aphel/crud"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/payload"
	"aphel/records"
)

const (
	codeNotFound = "reminder_not_found"
	longestNote  = 500
	refused      = "invalid reminder"
	noteOfRecord = "notes.note"
)

type updateRequest struct {
	_          payload.Strict
	RemindAt   *string                  `json:"remind_at"`
	Note       payload.Optional[string] `json:"note"`
	Status     *reminders.Status        `json:"status"`
	RecordType payload.Optional[string] `json:"record_type"`
	RecordID   payload.Optional[string] `json:"record_id"`
}

type reminder struct {
	id        string
	record    *change.Ref
	title     *string
	remindAt  time.Time
	note      *string
	status    reminders.Status
	sentAt    *time.Time
	createdAt time.Time
	updatedAt time.Time
}

type filter struct {
	status string
	record *change.Ref
}

func (r *reminder) view() reminders.Reminder {
	shown := reminders.Reminder{
		ID: r.id, RemindAt: clock.Text(r.remindAt), Note: r.note, Status: r.status, SentAt: clock.OptionalText(r.sentAt),
		CreatedAt: clock.Text(r.createdAt), UpdatedAt: clock.Text(r.updatedAt),
	}
	if r.record != nil {
		shown.RecordType, shown.RecordID = &r.record.Type, &r.record.ID
		shown.Record = &timeline.LinkedRecord{Type: r.record.Type, ID: r.record.ID, Title: r.title}
	}
	return shown
}

func missing() error { return fault.New(fault.NotFound, codeNotFound, "reminder was not found") }

func filterOf(wanted reminders.Listed) (chosen filter, err error) {
	if wanted.Status != nil {
		if chosen.status = strings.TrimSpace(*wanted.Status); chosen.status != "" && !slices.Contains(reminders.Status("").Choices(), chosen.status) {
			return chosen, fault.Field(refused, "status", "must be pending, sent or dismissed")
		}
	}
	switch {
	case wanted.RecordType != nil && wanted.RecordID != nil:
		record, err := files.ParseRecord(*wanted.RecordType, *wanted.RecordID)
		chosen.record = &record
		return chosen, err
	case wanted.RecordType != nil || wanted.RecordID != nil:
		return chosen, fault.New(fault.Validation, "", "record_type and record_id must be sent together")
	}
	return chosen, nil
}

func list(ctx context.Context, wanted reminders.Listed, offset, limit int) ([]reminders.Reminder, int, error) {
	chosen, err := filterOf(wanted)
	if err != nil {
		return nil, 0, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := findPage(ctx, scope.UserID, chosen, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	if err := name(ctx, found); err != nil {
		return nil, 0, err
	}
	shown := make([]reminders.Reminder, len(found))
	for index := range found {
		shown[index] = found[index].view()
	}
	return shown, total, nil
}

func name(ctx context.Context, found []reminder) error {
	var subjects []change.Ref
	for _, one := range found {
		if one.record != nil {
			subjects = append(subjects, *one.record)
		}
	}
	labels, err := records.LabelsOf(ctx, subjects)
	if err != nil {
		return err
	}
	for index := range found {
		if record := found[index].record; record != nil {
			found[index].title = labels[*record].Title
		}
	}
	return nil
}

func find(ctx context.Context, written string) (*reminder, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found, err := findReminder(ctx, scope.UserID, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func get(ctx context.Context, id string) (*reminders.Reminder, error) {
	found, err := find(ctx, id)
	if err != nil {
		return nil, err
	}
	named := []reminder{*found}
	if err := name(ctx, named); err != nil {
		return nil, err
	}
	shown := named[0].view()
	return &shown, nil
}

func parseMoment(written string, problems *fault.Problems) (moment time.Time, valid bool) {
	moment, problem := payload.ParseMoment(strings.TrimSpace(written))
	if problem != "" {
		problems.Check("remind_at", "must be an RFC 3339 instant")
	}
	return moment, problem == ""
}

func tidyNote(written *string, problems *fault.Problems) *string {
	if written == nil {
		return nil
	}
	note := strings.TrimSpace(*written)
	if utf8.RuneCountInString(note) > longestNote {
		problems.Check("note", "must have at most 500 characters")
		return nil
	}
	if note == "" {
		return nil
	}
	return &note
}

func (r *reminder) requireSubject(problems *fault.Problems) error {
	if r.record == nil && r.note == nil && len(*problems) == 0 {
		problems.Check("note", "must be sent when the reminder has no record")
	}
	return problems.Failure(refused)
}

func create(ctx context.Context, wanted reminders.New) (*reminders.Reminder, error) {
	var problems fault.Problems
	added := &reminder{id: clock.NewID(), status: reminders.Pending}
	added.remindAt, _ = parseMoment(wanted.RemindAt, &problems)
	added.note = tidyNote(wanted.Note, &problems)
	record, err := resolve(ctx, wanted.RecordType, wanted.RecordID, &problems)
	if err != nil {
		return nil, err
	}
	added.record = record
	if err := added.requireSubject(&problems); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := insert(ctx, scope.UserID, added, clock.Now()); err != nil {
		return nil, err
	}
	return get(ctx, added.id)
}

func update(ctx context.Context, id string, wanted *updateRequest, expected *time.Time) (*reminders.Reminder, error) {
	current, err := find(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.updatedAt); err != nil {
		return nil, err
	}
	var problems fault.Problems
	if wanted.RemindAt != nil {
		if moment, valid := parseMoment(*wanted.RemindAt, &problems); valid && !moment.Equal(current.remindAt) {
			current.remindAt, current.status = moment, reminders.Pending
		}
	}
	if wanted.Note.Set {
		current.note = tidyNote(wanted.Note.Value, &problems)
	}
	if wanted.Status != nil {
		if *wanted.Status == reminders.Sent {
			problems.Check("status", "must be pending or dismissed")
		} else {
			current.status = *wanted.Status
		}
	}
	if wanted.RecordType.Set || wanted.RecordID.Set {
		var kind, record *string
		if current.record != nil {
			kind, record = &current.record.Type, &current.record.ID
		}
		if wanted.RecordType.Set {
			kind = wanted.RecordType.Value
		}
		if wanted.RecordID.Set {
			record = wanted.RecordID.Value
		}
		if current.record, err = resolve(ctx, kind, record, &problems); err != nil {
			return nil, err
		}
	}
	if err := current.requireSubject(&problems); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if saved, err := save(ctx, scope.UserID, current, clock.Now()); err != nil || !saved {
		if err == nil {
			err = missing()
		}
		return nil, err
	}
	return get(ctx, current.id)
}

func remove(ctx context.Context, written string) error {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return missing()
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	removed, err := deleteReminder(ctx, scope.UserID, id)
	if err == nil && !removed {
		return missing()
	}
	return err
}

func given(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func resolve(ctx context.Context, writtenKind, writtenID *string, problems *fault.Problems) (*change.Ref, error) {
	kind, id := given(writtenKind), given(writtenID)
	switch {
	case kind == "" && id == "":
		return nil, nil
	case id == "":
		problems.Check("record_id", "must be sent together with record_type")
		return nil, nil
	case kind == "":
		problems.Check("record_type", "must be sent together with record_id")
		return nil, nil
	}
	record, err := files.ParseRecord(kind, id)
	if err != nil {
		problems.Check("record_id", "record was not found")
		return nil, nil
	}
	readable := false
	if record.Type != noteOfRecord {
		readable, err = files.CanRead(ctx, record)
	}
	switch {
	case record.Type == noteOfRecord || fault.Is(err, files.CodeUnsupportedRecord):
		problems.Check("record_type", "reminders cannot be linked to this record type")
		return nil, nil
	case err == nil && !readable:
		problems.Check("record_id", "record was not found")
		return nil, nil
	}
	return &record, err
}

var operations = []any{
	module.Handle(reminders.List, module.Spec{
		Description: "Reminders of the acting user sorted by remind_at (needs a user actor): { status?: pending|sent|dismissed, record_type?, record_id?, page?, per_page? } -> { data, total }",
		Effect:      module.Reads,
	}, func(ctx context.Context, wanted reminders.ListInput) (*reminders.Page, error) {
		if _, err := access.Person(ctx); err != nil {
			return nil, err
		}
		offset, limit := wanted.Bounds()
		found, total, err := list(ctx, wanted.Listed, offset, limit)
		return &reminders.Page{Data: found, Total: total}, err
	}),
	module.Handle(reminders.Create, module.Spec{
		Description: "Create a reminder for the acting user (needs a user actor): { remind_at, note?, record_type?, record_id? }",
		Effect:      module.Writes, Durable: true,
	}, func(ctx context.Context, wanted reminders.New) (*reminders.Reminder, error) {
		if _, err := access.Person(ctx); err != nil {
			return nil, err
		}
		return create(ctx, wanted)
	}),
	module.Handle(reminders.Delete, module.Spec{
		Description: "Delete a reminder of the acting user (needs a user actor): { id }", Effect: module.Writes, Durable: true,
	}, func(ctx context.Context, chosen reminders.Chosen) (*reminders.Deleted, error) {
		if _, err := access.Person(ctx); err != nil {
			return nil, err
		}
		return &reminders.Deleted{Deleted: true}, remove(ctx, chosen.ID)
	}),
}
