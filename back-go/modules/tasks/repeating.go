package tasks

import (
	"context"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

func (p *preparation) recur(ctx context.Context, _ *database.Tx) error {
	due, before := moment(p.draft.Values, dueField), p.before.series
	zone, err := query.Zone(ctx)
	if err != nil {
		return err
	}
	switch {
	case p.recurrence.Value != nil:
		p.repeatBy(zone, due)
	case p.recurrence.Set && before.active():
		ended := *before
		ended.endedAt, p.saved = &p.now, &ended
	case !p.recurrence.Set && p.following && before.active():
		moved := *before
		if p.changed(dueField) && due != nil {
			moved.anchor = wall(zone, *due)
		}
		p.saved = &moved
	}
	if p.saved != nil {
		p.after.series = p.saved
	}
	if p.after.series.active() && due == nil && p.recurrence.Value == nil {
		p.problems.Check(dueField, needsDueDate)
	}
	if old, current := before.text(), p.after.series.text(); old != current {
		p.rule = &change.Field{Field: recurrenceField, Old: old, New: current}
	}
	return nil
}

func (p *preparation) repeatBy(zone *time.Location, due *time.Time) {
	if due == nil {
		if p.draft.Values[dueField] == nil {
			p.problems.Check(dueField, needsDueDate)
		}
		return
	}
	if p.creating() && p.text(statusField) != string(open) {
		p.problems.Check(recurrenceField, "only open tasks can recur")
		return
	}
	anchor := wall(zone, *due)
	repeated := p.recurrence.Value.rule(anchor, p.problems)
	if repeated == nil {
		return
	}
	id := clock.NewID()
	if p.before.series != nil {
		id = p.before.series.id
	}
	if p.before.occurrence == nil {
		p.after.occurrence = &occurrence{id, 1}
	}
	p.saved = &series{id: id, rule: repeated, anchor: anchor}
}

func (d *details) follow(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if slices.Contains(write.Events, eventReopened) && d.before.occurrence != nil {
		return discardNext(ctx, tx, *d.before.occurrence)
	}
	if slices.Contains(write.Events, eventCompleted) && d.after.series.active() {
		return d.repeat(ctx, tx, write)
	}
	return nil
}

func discardNext(ctx context.Context, tx *database.Tx, reopened occurrence) error {
	id, err := findUntouched(ctx, tx, reopened.seriesID, reopened.index+1)
	if err != nil || id == nil {
		return err
	}
	if err := records.Discard(ctx, tx, entity, *id); err != nil {
		return err
	}
	return leaveSeries(ctx, tx, *id)
}

func (d *details) repeat(ctx context.Context, tx *database.Tx, write *record.Write) error {
	due, current := moment(write.Values, dueField), d.after.occurrence
	if due == nil || current == nil || current.seriesID != d.after.series.id {
		return nil
	}
	taken, err := occurrenceExists(ctx, tx, current.seriesID, current.index+1)
	if err != nil || taken {
		return err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return err
	}
	next := d.after.series.nextDue(zone, *due, current.index+1, clock.Now())
	if next == nil {
		return nil
	}
	custom, err := copiedFields(ctx, tx, write)
	if err != nil {
		return err
	}
	pattern := d.after.series.template
	values := pattern.values(*next)
	kind, err := activityTypes.Find(ctx, tx, pattern.TypeID)
	if err != nil {
		return err
	}
	if kind == nil || !kind.Active {
		values[typeField] = write.Values[typeField]
	}
	if pattern.OwnerID != nil {
		if found, err := fields.Existing(ctx, tx, string(field.User), []string{*pattern.OwnerID}); err != nil {
			return err
		} else if len(found) == 0 {
			values[ownerField] = nil
		}
	}
	_, err = records.CreateIn(ctx, tx, entity, &records.Input{Values: values, Custom: custom, Derived: true, Extra: &details{
		action: repeating, after: state{links: pattern.Links, reminder: pattern.Reminder, occurrence: &occurrence{current.seriesID, current.index + 1}},
	}})
	return err
}

func copiedFields(ctx context.Context, tx *database.Tx, write *record.Write) (record.Values, error) {
	set, err := fields.Visible(ctx, write.Entity)
	if err != nil {
		return nil, err
	}
	stored, err := set.Values(ctx, tx, []string{write.Record.ID})
	copied := record.Values{}
	for _, known := range set.CustomFields() {
		if value := stored[write.Record.ID][known.Key]; value != nil && known.Access == fields.Editable && !known.IsFormula() {
			copied[known.Key] = value
		}
	}
	return copied, err
}

func removed(ctx context.Context, tx *database.Tx, write *record.Write) error {
	stored, err := loadState(ctx, tx, write.Record.ID)
	if err != nil {
		return err
	}
	known := &details{before: *stored, after: *stored}
	write.Extra, write.Changes = known, known.describe(write.Changes, stored, nil)
	return nil
}
