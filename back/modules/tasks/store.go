package tasks

import (
	"context"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/fault"
	"aphel/record"
)

type template struct {
	Title       string
	TypeID      string
	OwnerID     *string
	Priority    string
	Description *string
	Duration    *int64
	Reminder    *int
	RecordType  *string
	RecordID    *string
	Links       []tasks.Link
}

func optional(values record.Values, key string) *string {
	if text := written(values, key); text != "" {
		return &text
	}
	return nil
}

func templateOf(values record.Values, after *state) template {
	return template{
		Title: written(values, titleField), TypeID: written(values, typeField), OwnerID: optional(values, ownerField), Priority: written(values, priorityField),
		Description: optional(values, descriptionField), Duration: minutesOf(values), Reminder: after.reminder,
		RecordType: optional(values, recordTypeField), RecordID: optional(values, recordIDField), Links: after.links,
	}
}

func (t *template) values(due time.Time) record.Values {
	values := record.Values{
		titleField: t.Title, typeField: t.TypeID, statusField: string(open), priorityField: t.Priority, dueField: due.UTC().Format(time.RFC3339Nano),
	}
	for key, text := range map[string]*string{
		ownerField: t.OwnerID, descriptionField: t.Description, recordTypeField: t.RecordType, recordIDField: t.RecordID,
	} {
		if values[key] = nil; text != nil {
			values[key] = *text
		}
	}
	if t.Duration != nil {
		values[durationField] = *t.Duration
	}
	return values
}

type ruleColumns struct {
	frequency *string
	interval  *int
	weekdays  *string
	monthDay  *int
	until     *time.Time
	count     *int
}

func (c *ruleColumns) targets() []any {
	return []any{&c.frequency, &c.interval, &c.weekdays, &c.monthDay, &c.until, &c.count}
}

func (c *ruleColumns) rule() *rule {
	if c.frequency == nil {
		return nil
	}
	found := &rule{frequency: frequency(*c.frequency), interval: 1, monthDay: c.monthDay, until: c.until, count: c.count}
	if c.interval != nil {
		found.interval = max(*c.interval, 1)
	}
	if c.weekdays != nil {
		for _, day := range strings.Split(*c.weekdays, ",") {
			if known := weekday(strings.ToLower(strings.TrimSpace(day))); known.order() >= 0 {
				found.weekdays = append(found.weekdays, known)
			}
		}
	}
	return found
}

const ruleSelection = "rr.frequency, rr.interval_count, rr.weekdays, rr.month_day, rr.until_date, rr.max_count"

func loadState(ctx context.Context, q database.Querier, id string) (*state, error) {
	found, err := database.First(ctx, q, scanState, "SELECT "+activityTypes.Columns()+", a.reminder_minutes_before, a.recurrence_id, a.recurrence_index, "+ruleSelection+
		", rr.anchor_at, rr.title, rr.activity_type_id, rr.owner_id, rr.priority, rr.description, rr.duration_minutes, rr.reminder_minutes_before, "+
		"rr.record_type, rr.record_id, rr.links, rr.ended_at FROM tasks a JOIN task_types ON task_types.id = a.activity_type_id "+
		"LEFT JOIN task_recurrences rr ON rr.id = a.recurrence_id WHERE a.id = ?", id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, missing()
	}
	kept, err := linksOf(ctx, q, []string{id})
	for _, link := range kept[id] {
		found.links = append(found.links, tasks.Link{RecordType: link.Type, RecordID: link.ID})
	}
	return found, err
}

func scanState(row database.Row) (found state, err error) {
	var seriesID, title, typeID, priority *string
	var index *int
	var anchor, endedAt *time.Time
	var rules ruleColumns
	var pattern template
	var kept database.Stored[[]tasks.Link]
	targets := append(activityTypes.Targets(&found.kind), &found.reminder, &seriesID, &index)
	targets = append(targets, rules.targets()...)
	err = row.Scan(append(targets, &anchor, &title, &typeID, &pattern.OwnerID, &priority, &pattern.Description, &pattern.Duration, &pattern.Reminder,
		&pattern.RecordType, &pattern.RecordID, &kept, &endedAt)...)
	if err != nil || seriesID == nil || index == nil {
		return found, err
	}
	found.occurrence = &occurrence{*seriesID, *index}
	if repeated := rules.rule(); repeated != nil {
		pattern.Title, pattern.TypeID, pattern.Priority, pattern.Links = *title, *typeID, *priority, kept.Value
		found.series = &series{id: *seriesID, rule: repeated, anchor: *anchor, template: pattern, endedAt: endedAt}
	}
	return found, nil
}

func linksOf(ctx context.Context, q database.Querier, ids []string) (map[string][]change.Ref, error) {
	found := map[string][]change.Ref{}
	if len(ids) == 0 {
		return found, nil
	}
	_, err := database.Select(ctx, q, func(row database.Row) (link change.Ref, err error) {
		var owner string
		if err = row.Scan(&owner, &link.Type, &link.ID); err == nil {
			found[owner] = append(found[owner], link)
		}
		return link, err
	}, database.NewStatement("SELECT activity_id, record_type, record_id FROM task_links WHERE activity_id IN ").AddList(ids).Add(" ORDER BY id"))
	return found, err
}

func saveLinks(ctx context.Context, tx *database.Tx, id string, links []tasks.Link, replacing bool) error {
	if replacing {
		if _, err := database.Exec(ctx, tx, "DELETE FROM task_links WHERE activity_id = ?", id); err != nil {
			return err
		}
	}
	if len(links) == 0 {
		return nil
	}
	now := clock.Now()
	statement := database.NewStatement("INSERT INTO task_links (id, activity_id, record_type, record_id, created_at) VALUES ")
	for index, link := range links {
		if index > 0 {
			statement.Add(", ")
		}
		statement.Add("(?, ?, ?, ?, ?)", clock.NewID(), id, link.RecordType, link.RecordID, now)
	}
	_, err := database.Run(ctx, tx, statement)
	return err
}

func saveSeries(ctx context.Context, tx *database.Tx, saved *series, now time.Time) error {
	pattern, repeated := &saved.template, saved.rule
	links, err := database.JSON(append([]tasks.Link{}, pattern.Links...))
	if err != nil {
		return err
	}
	var days *string
	if len(repeated.weekdays) > 0 {
		joined := strings.Join(namesOf(repeated.weekdays), ",")
		days = &joined
	}
	columns := []string{
		"frequency", "interval_count", "weekdays", "month_day", "until_date", "max_count", "anchor_at", "title", "activity_type_id", "owner_id", "priority",
		"description", "duration_minutes", "reminder_minutes_before", "record_type", "record_id", "links", "ended_at", "updated_at",
	}
	updates := make([]string, len(columns))
	for index, column := range columns {
		updates[index] = column + " = VALUES(" + column + ")"
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO task_recurrences (id, "+strings.Join(columns, ", ")+", created_at) VALUES ("+database.Marks(len(columns)+2)+
		") ON DUPLICATE KEY UPDATE "+strings.Join(updates, ", "),
		saved.id, repeated.frequency, repeated.interval, days, repeated.monthDay, repeated.until, repeated.count, saved.anchor, pattern.Title, pattern.TypeID,
		pattern.OwnerID, pattern.Priority, pattern.Description, pattern.Duration, pattern.Reminder, pattern.RecordType, pattern.RecordID, links, saved.endedAt, now, now)
	return err
}

func findUntouched(ctx context.Context, tx *database.Tx, seriesID string, index int) (*string, error) {
	return database.First(ctx, tx, database.Value[string], "SELECT id FROM tasks WHERE recurrence_id = ? AND recurrence_index = ? "+
		"AND deleted_at IS NULL AND status = 'open' AND updated_at = created_at FOR UPDATE", seriesID, index)
}

func leaveSeries(ctx context.Context, tx *database.Tx, id string) error {
	_, err := database.Exec(ctx, tx, "UPDATE tasks SET recurrence_id = NULL, recurrence_index = NULL, updated_at = updated_at WHERE id = ?", id)
	return err
}

func occurrenceExists(ctx context.Context, tx *database.Tx, seriesID string, index int) (bool, error) {
	found, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM tasks WHERE recurrence_id = ? AND recurrence_index = ?", seriesID, index)
	return found != nil, err
}

func unlink(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	for _, statement := range []string{
		"DELETE FROM task_links WHERE record_type = ? AND record_id = ?",
		"UPDATE tasks SET record_type = NULL, record_id = NULL WHERE record_type = ? AND record_id = ?",
		"UPDATE task_recurrences SET record_type = NULL, record_id = NULL WHERE record_type = ? AND record_id = ?",
	} {
		if _, err := database.Exec(ctx, tx, statement, subject.Type, subject.ID); err != nil {
			return err
		}
	}
	return nil
}

func keyTaken(err error) error {
	if database.Duplicated(err) {
		return fault.New(fault.Conflict, codeKeyTaken, "another activity type already uses this key")
	}
	return err
}

func linkedRecord(ctx context.Context, q database.Querier, id string) (*change.Ref, error) {
	found, err := database.First(ctx, q, func(row database.Row) (subject [2]*string, err error) {
		return subject, row.Scan(&subject[0], &subject[1])
	}, "SELECT record_type, record_id FROM tasks WHERE id = ?", id)
	if err != nil || found == nil || found[0] == nil || found[1] == nil {
		return nil, err
	}
	return &change.Ref{Type: *found[0], ID: *found[1]}, nil
}
