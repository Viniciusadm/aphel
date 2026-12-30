package tasks

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"aphel/access"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/tasks"
	"aphel/contracts/timeline"
	"aphel/fault"
	"aphel/field"
	"aphel/files"
	"aphel/period"
	"aphel/query"
)

func readsTasks(scope *access.Scope) bool { return scope.Has(crm.ReadTasks) }

func pendingSettings(settings *dashboard.Settings) (mine bool, limit int) {
	settings.Integer("stale_days", 14, 1, 365)
	return settings.Boolean("only_mine", true), int(settings.Integer("limit", 5, 1, 20))
}

func before(moment time.Time) query.Filter {
	return *query.Where(dueField, "lt", field.MomentText(moment))
}

func from(moment time.Time) query.Filter {
	return *query.Where(dueField, "gte", field.MomentText(moment))
}

type bucket struct {
	Count int   `json:"count"`
	Items []any `json:"items"`
}

type dueTask struct {
	ID       string                 `json:"id"`
	Title    *string                `json:"title"`
	Priority *string                `json:"priority"`
	DueAt    *string                `json:"due_at"`
	Owner    *files.User            `json:"owner"`
	Record   *timeline.LinkedRecord `json:"record"`
	Company  *tasks.ActivityCompany `json:"company"`
}

var pendingSource = &dashboard.Source{
	Key: "tasks.pending", Collection: "pending", Available: readsTasks,
	Data: func(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
		settings := dashboard.ReadSettings(written)
		mine, limit := pendingSettings(settings)
		if _, problems := settings.Finish(); len(problems) > 0 {
			return nil, problems.Failure("invalid widget settings")
		}
		if err := access.Require(ctx, crm.ReadTasks); err != nil {
			return nil, fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission tasks.read")
		}
		tomorrow := period.LocalDay(view.Now, view.Zone).AddDate(0, 0, 1)
		starts, ends := period.StartOfDay(view.Zone, tomorrow), period.StartOfDay(view.Zone, tomorrow.AddDate(0, 0, 1))
		answer := map[string]*bucket{}
		for key, conditions := range map[string][]query.Filter{
			"overdue": {before(view.Now)}, "due_today": {from(view.Now), before(starts)}, "due_tomorrow": {from(starts), before(ends)},
		} {
			conditions = append(conditions, *query.Where(statusField, "eq", string(open)))
			if mine && view.Subject == nil {
				conditions = append(conditions, *query.Where(ownerField, "eq", "me"))
			}
			found, err := fillBucket(ctx, view.Filters(conditions...), limit)
			if err != nil {
				return nil, err
			}
			answer[key] = found
		}
		return answer, nil
	},
}

func fillBucket(ctx context.Context, conditions []query.Filter, limit int) (*bucket, error) {
	filled := &bucket{Items: []any{}}
	visible, _, err := visibility(ctx)
	if err != nil || !visible(dueField) {
		return filled, err
	}
	ids, total, err := query.List(ctx, entity, &query.Query{Filter: query.And(conditions...), Sort: query.ParseSort(dueField), Limit: limit})
	if err != nil {
		return nil, err
	}
	found, err := load(ctx, ids)
	filled.Count = total
	for index := range found {
		one := &found[index]
		item := dueTask{ID: one.ID, DueAt: one.DueAt, Company: one.Company}
		if visible(titleField) {
			item.Title = &one.Title
		}
		if visible(priorityField) {
			item.Priority = &one.Priority
		}
		if visible(ownerField) {
			item.Owner = one.Owner
		}
		if visible(recordTypeField) && visible(recordIDField) && one.recordShown {
			item.Record = one.Record
		}
		filled.Items = append(filled.Items, item)
	}
	return filled, err
}

func countOf(value *decimal.Decimal) int64 {
	if value == nil {
		return 0
	}
	return value.IntPart()
}

var summarySource = &dashboard.Source{
	Key: "tasks.summary", Collection: "summary", Available: readsTasks,
	Data: func(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
		totals := map[string]any{"pending_tasks": nil, "completed_activities": nil, "previous": nil}
		previous := map[string]any{"completed_activities": nil}
		if access.Require(ctx, crm.ReadTasks) == nil {
			_, pending, err := query.List(ctx, entity, &query.Query{Filter: query.And(view.Filters(*query.Where(statusField, "eq", string(open)))...), Limit: 1})
			if err != nil {
				return nil, err
			}
			found, err := view.Totals(ctx, kind, []query.Filter{*query.Where(statusField, "eq", string(done))}, []query.Metric{{Function: query.Count}}, completedField)
			if err != nil {
				return nil, err
			}
			totals["pending_tasks"], totals["completed_activities"] = pending, countOf(found.Total(query.CountMetric))
			previous["completed_activities"] = countOf(found.PreviousTotal(query.CountMetric))
		}
		if view.Previous != nil {
			totals["previous"] = previous
		}
		return totals, nil
	},
}

const (
	usualRanking = 5
	mostRanked   = 20
)

func readRanking(settings *dashboard.Settings) (limit int64, byType bool) {
	return settings.Integer("limit", usualRanking, 1, mostRanked), settings.Boolean("by_type", false)
}

var rankingWidget = &dashboard.Widget{
	Key: "team_activity_ranking", Title: "Ranking de atividades da equipe", Category: "overview", Permissions: []access.Permission{crm.ReadTasks},
	Size: dashboard.Medium, Defaults: map[string]any{"limit": usualRanking, "by_type": false},
	Normalize: func(settings *dashboard.Settings) { readRanking(settings) },
	Data: func(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
		limit, byType := readRanking(dashboard.ReadSettings(written))
		ranking, err := rank(ctx, view, uint32(limit), nil, ownerField)
		if err != nil {
			return nil, err
		}
		types := map[string][]any{}
		if byType && len(ranking.Rows) > 0 {
			if types, err = rankTypes(ctx, view, ranking.Rows); err != nil {
				return nil, err
			}
		}
		rows := make([]any, len(ranking.Rows))
		for index := range ranking.Rows {
			row := &ranking.Rows[index]
			owner := row.Groups[0]
			rows[index] = map[string]any{
				"position": index + 1, "user_id": owner.Value, "name": owner.Label, "count": countOf(row.Values[0]),
				"types": append([]any{}, types[filled(owner.Value)]...),
			}
		}
		return map[string]any{"by_type": byType, "rows": rows, "total": countOf(ranking.Total(query.CountMetric))}, nil
	},
}

func rank(ctx context.Context, view *dashboard.View, limit uint32, extra []query.Filter, groups ...string) (*query.Aggregated, error) {
	conditions := append([]query.Filter{*query.Where(statusField, "eq", string(done))}, extra...)
	wanted := &query.Aggregate{
		Type: kind, Filter: query.And(view.Filters(conditions...)...), Metrics: &[]query.Metric{{Function: query.Count}}, Period: view.Within(completedField),
		Sort: []query.AggregateSort{{Key: query.CountMetric, Direction: "desc"}}, Limit: &limit,
	}
	for _, group := range groups {
		wanted.Groups = append(wanted.Groups, query.GroupBy{Field: group})
	}
	return query.RunAggregate(ctx, wanted)
}

func rankTypes(ctx context.Context, view *dashboard.View, rows []query.Row) (map[string][]any, error) {
	var owners []any
	var either []query.Filter
	for index := range rows {
		if owner := rows[index].Groups[0].Value; owner != nil {
			owners = append(owners, *owner)
		} else {
			either = append(either, *query.Where(ownerField, "is_empty", nil))
		}
	}
	if len(owners) > 0 {
		either = append(either, *query.Where(ownerField, "in", owners))
	}
	breakdown, err := rank(ctx, view, mostInCalendar, []query.Filter{*query.Or(either...)}, ownerField, typeField)
	if err != nil {
		return nil, err
	}
	types := map[string][]any{}
	for index := range breakdown.Rows {
		row := &breakdown.Rows[index]
		owner := filled(row.Groups[0].Value)
		types[owner] = append(types[owner], map[string]any{"id": row.Groups[1].Value, "name": row.Groups[1].Label, "count": countOf(row.Values[0])})
	}
	return types, nil
}

var timelineSource = &timeline.Source{
	Key:     "activity",
	Kinds:   []timeline.Kind{{Key: "activity", Labels: field.Localized("Tasks", "Tarefas"), HiddenPrefixes: []string{"activity."}}},
	Entries: timelineEntries,
}

func timelineEntries(ctx context.Context, request *timeline.Request) ([]timeline.Entry, error) {
	allowed, err := hasRead(ctx)
	if err != nil || !allowed || !request.Wants("activity") {
		return nil, err
	}
	found, err := timelineActivities(ctx, request)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	if err := nameSubjects(ctx, found); err != nil {
		return nil, err
	}
	ids := make([]string, len(found))
	for index := range found {
		ids[index] = found[index].ID
	}
	added, err := contributions(ctx, ids)
	if err != nil {
		return nil, err
	}
	visible, _, err := visibility(ctx)
	if err != nil {
		return nil, err
	}
	entries := make([]timeline.Entry, len(found))
	for index := range found {
		entries[index] = found[index].timeline(request, visible)
		for key, value := range added[ids[index]] {
			if _, taken := entries[index].Metadata.(map[string]any)[key]; !taken {
				entries[index].Metadata.(map[string]any)[key] = value
			}
		}
	}
	return entries, nil
}

func (a *activity) timeline(request *timeline.Request, visible func(string) bool) timeline.Entry {
	entry := timeline.Entry{ID: "activity:" + a.ID, Kind: "activity", OccurredAt: a.occurred, Actor: a.author}
	if entry.Actor == nil {
		entry.Actor = a.Owner
	}
	if visible(titleField) {
		entry.Title = a.Title
	}
	if visible(descriptionField) {
		entry.Body = a.Description
	}
	about := a.Record
	if about != nil && a.recordShown && (about.Type != request.Subject.Type || about.ID != request.Subject.ID) && visible(recordTypeField) && visible(recordIDField) {
		entry.Record = about
	}
	metadata := map[string]any{"activity_id": a.ID}
	for key, value := range map[string]any{
		statusField: a.Status, priorityField: a.Priority, dueField: a.DueAt, completedField: a.CompletedAt, durationField: a.DurationMinutes,
	} {
		if visible(key) {
			metadata[key] = value
		}
	}
	if visible(typeField) {
		metadata["activity_type"] = a.Type
	}
	if visible(ownerField) {
		metadata["owner"] = a.Owner
	}
	if visible(placeFields[0]) && visible(placeFields[1]) {
		metadata["location"] = a.describedPlace(visible)
	}
	entry.Metadata = metadata
	return entry
}

func (a *activity) describedPlace(visible func(string) bool) any {
	if a.Location == nil {
		return nil
	}
	shown := map[string]any{"latitude": a.latitude, "longitude": a.longitude, "map_url": a.Location.MapURL}
	if visible(placeFields[2]) {
		shown["accuracy_m"] = a.LocationAccuracy
	}
	if visible(placeFields[3]) {
		shown["captured_at"] = a.Location.CapturedAt
	}
	return shown
}
