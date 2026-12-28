package tasks

import (
	"context"
	"strings"
	"time"

	"aphel/access"
	"aphel/contracts/calendar"
	"aphel/contracts/crm"
	"aphel/fields"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const calendarKey = "tasks"

var calendarSource = &calendar.Source{Key: calendarKey, Categories: calendarCategories, Entries: calendarEntries, Reschedule: reschedule}

func visibility(ctx context.Context) (func(string) bool, *fields.Set, error) {
	set, err := fields.Visible(ctx, entity)
	return func(key string) bool { return set.Active(key) != nil }, set, err
}

func (t *activityType) category() calendar.Category {
	return calendar.Category{Source: calendarKey, ID: t.ID, Name: t.Name, Icon: t.Icon, Color: t.Color}
}

func calendarCategories(ctx context.Context) ([]calendar.Category, error) {
	if access.Require(ctx, crm.ReadTasks) != nil {
		return nil, nil
	}
	visible, _, err := visibility(ctx)
	if err != nil || !visible(typeField) {
		return nil, err
	}
	found, err := listTypes(ctx, false)
	categories := make([]calendar.Category, len(found))
	for index := range found {
		categories[index] = found[index].category()
	}
	return categories, err
}

func filled(text *string) string {
	if text == nil {
		return ""
	}
	return strings.TrimSpace(*text)
}

func calendarEntries(ctx context.Context, wanted *calendar.Query) (*calendar.Batch, error) {
	batch := &calendar.Batch{}
	if access.Require(ctx, crm.ReadTasks) != nil {
		return batch, nil
	}
	visible, set, err := visibility(ctx)
	if err != nil || !visible(titleField) || !visible(dueField) {
		return batch, err
	}
	filter, err := dueWithin(wanted.From, wanted.To, wanted.Status)
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]*string{ownerField: wanted.OwnerID, typeField: wanted.CategoryID, statusField: wanted.Status} {
		if text := filled(value); text != "" {
			filter.Conditions = append(filter.Conditions, *query.Where(key, "eq", text))
		}
	}
	if team := filled(wanted.TeamID); team != "" {
		filter.Conditions = append(filter.Conditions, *query.Where("owner_team", "in", []any{team}))
	}
	ids, total, err := query.List(ctx, entity, &query.Query{Filter: filter, Sort: query.ParseSort("due_at,created_at"), Limit: mostInCalendar})
	if err != nil {
		return nil, err
	}
	found, err := findActivities(ctx, ids)
	if err != nil {
		return nil, err
	}
	changeable, err := query.Allowed(ctx, entity, crm.UpdateTasks, ids)
	if err != nil {
		return nil, err
	}
	editable := map[string]bool{}
	for _, id := range changeable {
		editable[id] = set.Active(dueField).Access == fields.Editable
	}
	batch.Total, batch.Truncated = total, total > mostInCalendar
	for index := range found {
		batch.Items = append(batch.Items, found[index].entry(visible, editable[found[index].ID]))
	}
	return batch, nil
}

func (a *activity) entry(visible func(string) bool, editable bool) calendar.Entry {
	shown := calendar.Entry{
		ID: calendarKey + ":" + a.ID, Source: calendarKey, RecordID: a.ID, Title: a.Title, DueAt: *a.DueAt, Category: calendar.Category{Source: calendarKey},
		Href: "/tasks/" + a.ID, UpdatedAt: a.UpdatedAt, CanUpdate: editable,
	}
	if visible(durationField) {
		shown.DurationMinutes = a.DurationMinutes
	}
	if visible(statusField) {
		shown.Status, shown.Finished = a.Status, a.Status != string(open)
	}
	if visible(ownerField) && a.Owner != nil {
		shown.Owner = &calendar.Owner{ID: a.Owner.ID, Name: a.Owner.Name}
	}
	if visible(typeField) {
		shown.Category = calendar.Category{Source: calendarKey, ID: a.Type.ID, Name: a.Type.Name, Icon: a.Type.Icon, Color: a.Type.Color}
	}
	return shown
}

func reschedule(ctx context.Context, id, dueAt string, expected *time.Time) error {
	return records.Update(ctx, entity, id, &records.Input{Values: record.Values{dueField: dueAt}, Custom: record.Values{}, Expected: expected, Extra: &details{}})
}
