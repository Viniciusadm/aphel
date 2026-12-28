package tasks

import (
	"context"
	"strconv"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/tasks"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/files"
	"aphel/period"
	"aphel/record"
	"aphel/tenant"
)

type activity struct {
	tasks.ActivityResponse
	author      *files.User
	due         *time.Time
	created     time.Time
	updated     time.Time
	occurred    time.Time
	latitude    string
	longitude   string
	recordShown bool
}

const selection = "SELECT a.id, a.title, a.activity_type_id, t.`key`, t.name, t.icon, t.color, a.status, a.priority, a.due_at, a.completed_at, a.owner_id, ou.display_name, " +
	"a.created_by, cu.display_name, a.record_type, a.record_id, a.duration_minutes, a.description, a.location_latitude, a.location_longitude, a.location_accuracy_m, " +
	"a.location_captured_at, a.reminder_minutes_before, a.created_at, a.updated_at, a.recurrence_id, a.recurrence_index, rr.ended_at, " + ruleSelection +
	" FROM tasks a JOIN task_types t ON t.id = a.activity_type_id LEFT JOIN task_recurrences rr ON rr.id = a.recurrence_id " +
	"LEFT JOIN users ou ON ou.id = a.owner_id LEFT JOIN users cu ON cu.id = a.created_by WHERE a.deleted_at IS NULL AND "

func person(id, name *string) *files.User {
	if id == nil {
		return nil
	}
	found := &files.User{ID: *id}
	if name != nil {
		found.Name = *name
	}
	return found
}

func scanActivity(row database.Row) (found activity, err error) {
	var ownerName, authorName, latitude, longitude, seriesID *string
	var completed, captured, ended *time.Time
	var index *int
	var rules ruleColumns
	targets := []any{
		&found.ID, &found.Title, &found.TypeID, &found.Type.Key, &found.Type.Name, &found.Type.Icon, &found.Type.Color, &found.Status, &found.Priority, &found.due,
		&completed, &found.OwnerID, &ownerName, &found.CreatedBy, &authorName, &found.RecordType, &found.RecordID, &found.DurationMinutes, &found.Description,
		&latitude, &longitude, &found.LocationAccuracy, &captured, &found.ReminderMinutesBefore, &found.created, &found.updated, &seriesID, &index, &ended,
	}
	if err = row.Scan(append(targets, rules.targets()...)...); err != nil {
		return found, err
	}
	found.Type.ID, found.Owner, found.author = found.TypeID, person(found.OwnerID, ownerName), person(found.CreatedBy, authorName)
	found.DueAt, found.CompletedAt = clock.OptionalText(found.due), clock.OptionalText(completed)
	found.CreatedAt, found.UpdatedAt = clock.Text(found.created), clock.Text(found.updated)
	if found.occurred = found.created; completed != nil {
		found.occurred = *completed
	}
	if found.RecordType != nil && found.RecordID != nil {
		found.Record = &timeline.LinkedRecord{Type: *found.RecordType, ID: *found.RecordID}
	}
	found.place(latitude, longitude, captured)
	if repeated := rules.rule(); repeated != nil && seriesID != nil && index != nil {
		found.Recurrence = repeated.view(*seriesID, *index, ended != nil)
	}
	return found, nil
}

func (a *activity) place(latitude, longitude *string, captured *time.Time) {
	if latitude == nil || longitude == nil || captured == nil {
		a.LocationAccuracy = nil
		return
	}
	a.latitude, a.longitude = *latitude, *longitude
	north, _ := strconv.ParseFloat(*latitude, 64)
	east, _ := strconv.ParseFloat(*longitude, 64)
	a.Location = &tasks.ActivityLocation{
		Latitude: north, Longitude: east, Accuracy: a.LocationAccuracy, CapturedAt: clock.Text(*captured), MapURL: mapURL(*latitude, *longitude),
	}
	a.LocationLatitude, a.LocationLongitude, a.LocationCapturedAt = &north, &east, &a.Location.CapturedAt
}

func (r *rule) view(seriesID string, index int, ended bool) *tasks.ActivityRecurrence {
	shown := &tasks.ActivityRecurrence{
		SeriesID: seriesID, Index: index, Frequency: string(r.frequency), Interval: r.interval, ByWeekday: namesOf(r.weekdays), MonthDay: r.monthDay,
		Count: r.count, Rule: r.String(), Ended: ended,
	}
	if r.until != nil {
		until := r.until.Format(period.DayLayout)
		shown.Until = &until
	}
	return shown
}

func findActivities(ctx context.Context, ids []string) ([]activity, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, scanActivity, database.NewStatement(selection+"a.id IN ").AddList(ids))
	if err != nil {
		return nil, err
	}
	places := make(map[string]int, len(found))
	for index := range found {
		places[found[index].ID] = index
	}
	ordered := make([]activity, 0, len(found))
	for _, id := range ids {
		if index, known := places[id]; known {
			ordered = append(ordered, found[index])
		}
	}
	kept, err := linksOf(ctx, db, ids)
	for index := range ordered {
		ordered[index].Links = []timeline.LinkedRecord{}
		for _, link := range kept[ordered[index].ID] {
			ordered[index].Links = append(ordered[index].Links, timeline.LinkedRecord{Type: link.Type, ID: link.ID})
		}
	}
	return ordered, err
}

func relatedIDs(ctx context.Context, entity *record.Entity, column string, ids []string) (map[change.Ref]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found := map[change.Ref]string{}
	_, err = database.Select(ctx, db, func(row database.Row) (related *string, err error) {
		var id string
		if err = row.Scan(&id, &related); err == nil && related != nil {
			found[entity.Ref(id)] = strings.ToLower(*related)
		}
		return related, err
	}, database.NewStatement("SELECT id, "+database.Quote(column)+" FROM "+database.Quote(entity.Table)+" WHERE id IN ").AddList(ids))
	return found, err
}
