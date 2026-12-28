package tasks

import (
	"context"
	"fmt"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	titleField       = "title"
	typeField        = "activity_type_id"
	statusField      = "status"
	priorityField    = "priority"
	dueField         = "due_at"
	completedField   = "completed_at"
	ownerField       = "owner_id"
	recordTypeField  = "record_type"
	recordIDField    = "record_id"
	durationField    = "duration_minutes"
	descriptionField = "description"
	linksField       = "links"
	reminderField    = "reminder_minutes_before"
	recurrenceField  = "recurrence"

	recordMissing    = "record was not found"
	unlinkable       = "tasks cannot be linked to this record type"
	alreadyCompleted = "activity_already_completed"
	alreadyOpen      = "activity_already_open"
)

type action int

const (
	editing action = iota
	completing
	reopening
	repeating
)

type state struct {
	links      []tasks.Link
	reminder   *int
	occurrence *occurrence
	series     *series
	kind       activityType
}

type details struct {
	action     action
	links      *[]tasks.Link
	location   payload.Optional[locationRequest]
	reminder   payload.Optional[int64]
	recurrence payload.Optional[ruleRequest]
	following  bool

	before  state
	after   state
	saved   *series
	trusted bool
	rule    *change.Field
	place   *place
}

type preparation struct {
	*details
	draft    *record.Draft
	old      record.Values
	problems *fault.Problems
	now      time.Time
}

func (p *preparation) creating() bool { return p.draft.Mode == record.Creating }

func (p *preparation) text(key string) string { return written(p.draft.Values, key) }

func (p *preparation) changed(key string) bool { return p.draft.Values[key] != p.old[key] }

func prepare(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (record.WriteHook, error) {
	known, given := draft.Extra.(*details)
	if !given {
		known = &details{}
		draft.Extra = known
	}
	p := &preparation{details: known, draft: draft, old: record.Values{}, problems: problems, now: clock.Now()}
	if draft.Before != nil {
		p.old = draft.Before.Values
		before, err := loadState(ctx, tx, draft.Record.ID)
		if err != nil {
			return nil, err
		}
		p.before, p.after = *before, *before
	}
	if known.action == repeating {
		draft.Events = []string{eventCreated}
		return known.store, p.chooseType(ctx, tx)
	}
	if err := p.act(); err != nil {
		return nil, err
	}
	for _, step := range []func(context.Context, *database.Tx) error{p.chooseType, p.complete, p.link, p.measure, p.recur} {
		if err := step(ctx, tx); err != nil {
			return nil, err
		}
	}
	if len(*problems) > 0 {
		return nil, nil
	}
	return p.settle(ctx, tx)
}

func (p *preparation) act() error {
	values := p.draft.Values
	switch p.action {
	case completing:
		if p.old[statusField] == string(done) {
			return fault.New(fault.Conflict, alreadyCompleted, "the activity is already done")
		}
		values[statusField] = string(done)
	case reopening:
		if p.old[statusField] == string(open) {
			return fault.New(fault.Conflict, alreadyOpen, "the activity is already open")
		}
		values[statusField], values[completedField] = string(open), p.old[completedField]
	}
	for key, usual := range map[string]string{statusField: string(open), priorityField: string(normal)} {
		if values[key] == nil {
			if values[key] = p.old[key]; p.creating() {
				values[key] = usual
			}
		}
	}
	return nil
}

func (p *preparation) chooseType(ctx context.Context, tx *database.Tx) error {
	wanted := p.text(typeField)
	if !p.creating() && wanted == p.old[typeField] {
		return nil
	}
	if wanted == "" && p.creating() {
		usual, err := usualType(ctx, tx)
		if err != nil {
			return err
		}
		if usual == nil {
			p.problems.Check(typeField, "there is no active activity type")
			return nil
		}
		p.after.kind, p.draft.Values[typeField] = *usual, usual.ID
		return nil
	}
	if wanted == "" {
		p.problems.Check(typeField, typeMissing)
		return nil
	}
	found, err := activityTypes.Find(ctx, tx, wanted)
	if err != nil || found == nil {
		return err
	}
	if !found.Active && p.action != repeating {
		p.problems.Check(typeField, "activity type is inactive")
	}
	p.after.kind = *found
	return nil
}

func (p *preparation) complete(context.Context, *database.Tx) error {
	values, written := p.draft.Values, p.draft.Values[completedField]
	wasDone, isDone := p.old[statusField] == string(done), values[statusField] == string(done)
	given := written != nil && written != p.old[completedField]
	switch {
	case !isDone:
		if values[completedField] = nil; given {
			p.problems.Check(completedField, "only done tasks have a completion time")
		}
	case written == nil && wasDone:
		values[completedField] = p.old[completedField]
	case written == nil:
		values[completedField] = field.MomentText(p.now)
	}
	return nil
}

func (p *preparation) link(ctx context.Context, _ *database.Tx) error {
	kind, id := p.text(recordTypeField), p.text(recordIDField)
	if p.changed(recordTypeField) || p.changed(recordIDField) {
		switch {
		case kind != "" && id == "":
			p.problems.Check(recordIDField, "must be sent together with record_type")
		case kind == "" && id != "":
			p.problems.Check(recordTypeField, "must be sent together with record_id")
		case kind != "" && !p.trusted:
			subject, err := p.target(ctx, kind, id, "")
			if err != nil {
				return err
			}
			if subject != nil {
				kind, id = subject.Type, subject.ID
				p.draft.Values[recordTypeField], p.draft.Values[recordIDField] = kind, id
			}
		}
	}
	parent := tasks.Link{RecordType: kind, RecordID: id}
	if p.links == nil {
		p.after.links = slices.DeleteFunc(slices.Clone(p.before.links), func(link tasks.Link) bool { return link == parent })
		return nil
	}
	if len(*p.links) > mostLinks {
		p.problems.Check(linksField, "an activity can have at most 20 links")
		return nil
	}
	p.after.links = nil
	for index, link := range *p.links {
		subject, err := p.target(ctx, link.RecordType, link.RecordID, linkPath(index))
		if err != nil {
			return err
		}
		if subject == nil {
			continue
		}
		if known := (tasks.Link{RecordType: subject.Type, RecordID: subject.ID}); known != parent && !slices.Contains(p.after.links, known) {
			p.after.links = append(p.after.links, known)
		}
	}
	return nil
}

func linkPath(index int) string { return fmt.Sprintf("links.%d.", index) }

func (p *preparation) target(ctx context.Context, kind, id, path string) (*change.Ref, error) {
	subject, err := files.ParseRecord(kind, id)
	if err != nil {
		p.problems.Check(path+recordIDField, recordMissing)
		return nil, nil
	}
	if subject.Type == crm.Activity || subject.Type == crm.Note {
		p.problems.Check(path+recordTypeField, unlinkable)
		return nil, nil
	}
	readable, err := files.CanRead(ctx, subject)
	switch {
	case err != nil && fault.From(err).Code != "":
		p.problems.Check(path+recordTypeField, unlinkable)
		return nil, nil
	case err != nil:
		return nil, err
	case !readable:
		p.problems.Check(path+recordIDField, recordMissing)
		return nil, nil
	}
	return &subject, nil
}

func (p *preparation) measure(context.Context, *database.Tx) error {
	values := p.draft.Values
	if len([]rune(p.text(titleField))) > longestTitle && p.changed(titleField) {
		p.problems.Check(titleField, "must have at most 255 characters")
	}
	if minutes, ok := values[durationField].(int64); ok && p.changed(durationField) {
		whole(minutes, longestDuration, durationField, "must be an integer between 0 and 10080", p.problems)
	}
	if len([]rune(p.text(descriptionField))) > longestText && p.changed(descriptionField) {
		p.problems.Check(descriptionField, "must have at most 20000 characters")
	}
	if p.location.Set {
		if p.location.Value != nil {
			p.place = p.location.Value.check(p.now, p.problems)
		}
		p.place.onto(values)
	}
	switch {
	case p.reminder.Set:
		p.after.reminder = checkedReminder(p.reminder.Value, p.problems)
	case p.creating():
		usual := usualReminder
		p.after.reminder = &usual
	}
	return nil
}

func (p *preparation) settle(ctx context.Context, tx *database.Tx) (record.WriteHook, error) {
	if p.saved != nil && p.saved.active() {
		p.saved.template = templateOf(p.draft.Values, &p.after)
	}
	wasDone, isDone := p.old[statusField] == string(done), p.text(statusField) == string(done)
	switch {
	case p.creating():
		p.draft.Events = []string{eventCreated}
		return p.store, nil
	case p.action == completing:
		p.draft.Events = []string{eventCompleted}
	case p.action == reopening:
		p.draft.Events = []string{eventReopened}
	default:
		p.draft.Events = []string{eventUpdated}
		if !wasDone && isDone {
			p.draft.Events = append(p.draft.Events, eventCompleted)
		}
		if wasDone && p.text(statusField) == string(open) {
			p.draft.Events = append(p.draft.Events, eventReopened)
		}
	}
	if !p.dirty() {
		if p.saved == nil {
			return nil, nil
		}
		return nil, saveSeries(ctx, tx, p.saved, p.now)
	}
	if !wasDone && isDone {
		if err := completingHook.Run(ctx, tx, &completion{p.draft, p.details}); err != nil {
			return nil, err
		}
	}
	return p.store, nil
}

func (p *preparation) dirty() bool {
	return p.rule != nil || !slices.Equal(p.before.links, p.after.links) || !same(p.before.reminder, p.after.reminder) ||
		len(records.Between(p.draft.Entity, p.old, p.draft.Values)) > 0
}

func same(left, right *int) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func storing(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	if known := draft.Extra.(*details); known.saved != nil {
		return saveSeries(ctx, tx, known.saved, clock.Now())
	}
	return nil
}

func columns(ctx context.Context, draft *record.Draft, _ []change.Field) map[string]any {
	known, now := draft.Extra.(*details), clock.Now()
	due := moment(draft.Values, dueField)
	filled := map[string]any{}
	if draft.Mode == record.Creating {
		filled["created_by"], filled["created_at"], filled["updated_at"] = records.Creator(ctx), now, now
	}
	moved := draft.Before == nil || draft.Values[dueField] != draft.Before.Values[dueField] || !same(known.before.reminder, known.after.reminder)
	if moved {
		filled[reminderField], filled["reminder_at"] = known.after.reminder, reminderAt(due, known.after.reminder)
	}
	if moved || draft.Values[statusField] != string(open) || draft.Before.Values[statusField] != string(open) {
		filled["reminder_sent_at"] = nil
	}
	if current := known.after.occurrence; current != nil && (known.before.occurrence == nil || *known.before.occurrence != *current) {
		filled["recurrence_id"], filled["recurrence_index"] = current.seriesID, current.index
	}
	return filled
}

func (d *details) store(ctx context.Context, tx *database.Tx, write *record.Write) error {
	creating := write.Mode == record.Creating
	if creating || !slices.Equal(d.before.links, d.after.links) {
		if err := saveLinks(ctx, tx, write.Record.ID, d.after.links, !creating); err != nil {
			return err
		}
	}
	var before, after *state
	if after = &d.after; !creating {
		before = &d.before
	}
	write.Changes = d.describe(write.Changes, before, after)
	write.Then = d.follow
	return nil
}
