package boards

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"aphel/contracts/dashboard"
	"aphel/contracts/services"
	"aphel/contracts/tickets"
	"aphel/modules/tickets/desk"
	"aphel/query"
)

func widget(key, title string, size dashboard.Size, data func(ctx context.Context, view *dashboard.View, settings map[string]any) (any, error)) *dashboard.Widget {
	return &dashboard.Widget{Key: key, Title: title, Category: category, Permissions: permissions, Size: size, IgnoresPeriod: true, DisplaySafe: true, Data: data}
}

func Extensions() []any {
	attention := widget("tickets_attention", "Chamados em atenção", dashboard.Large, attention)
	attention.Defaults = map[string]any{"limit": usualAttention}
	attention.Normalize = func(settings *dashboard.Settings) { attentionLimit(settings) }
	return []any{
		widget("tickets_queue", "Fila de chamados", dashboard.Large, queue), widget("tickets_by_team", "Chamados por setor", dashboard.Large, byTeam),
		attention, widget("tickets_operations_brief", "Situação da operação", dashboard.Medium, brief), pending, briefTask,
	}
}

type stageCount struct {
	Name  *string `json:"name"`
	Count int64   `json:"count"`
}

type queueBoard struct {
	Open       int64 `json:"open"`
	Unassigned int64 `json:"unassigned"`
	Internal   int64 `json:"internal"`
	levels
	Stages []stageCount `json:"stages"`
}

func aggregate(ctx context.Context, conditions []query.Filter, groups ...query.GroupBy) (*query.Aggregated, int64, error) {
	wanted := &query.Aggregate{Type: tickets.Ticket, Filter: query.And(conditions...), Groups: groups, Metrics: &[]query.Metric{{Function: query.Count}}}
	if len(groups) > 0 {
		limit := uint32(mostStages)
		wanted.Limit, wanted.Sort = &limit, []query.AggregateSort{{Key: query.CountMetric, Direction: query.Descending}}
	}
	found, err := query.RunAggregate(ctx, wanted)
	if err != nil {
		return nil, 0, err
	}
	if total := found.Total(query.CountMetric); total != nil {
		return found, total.IntPart(), nil
	}
	return found, 0, nil
}

func queue(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
	conditions := openTickets(view)
	with := func(condition *query.Filter) []query.Filter {
		return append(conditions[:len(conditions):len(conditions)], *condition)
	}
	board := &queueBoard{}
	byStage, open, err := aggregate(ctx, conditions, query.GroupBy{Field: "stage_id"})
	if err != nil {
		return nil, err
	}
	board.Open = open
	if _, board.Unassigned, err = aggregate(ctx, with(query.Where("owner_id", query.IsEmpty, nil))); err != nil {
		return nil, err
	}
	if _, board.Internal, err = aggregate(ctx, with(query.Where("kind", query.Eq, tickets.Internal))); err != nil {
		return nil, err
	}
	known, err := worstDeadlines(ctx)
	if err != nil {
		return nil, err
	}
	shown, err := among(ctx, conditions, slices.Sorted(maps.Keys(known)))
	if err != nil {
		return nil, err
	}
	for _, id := range shown {
		board.add(known[id])
	}
	board.Stages, err = stageCounts(ctx, byStage)
	return board, err
}

func stageCounts(ctx context.Context, byStage *query.Aggregated) ([]stageCount, error) {
	var unnamed []string
	for index := range byStage.Rows {
		if group := byStage.Rows[index].Groups[0]; group.Label == nil && group.Value != nil {
			unnamed = append(unnamed, *group.Value)
		}
	}
	names, err := desk.StageNames(ctx, unnamed)
	stages := make([]stageCount, len(byStage.Rows))
	for index := range byStage.Rows {
		group, value := byStage.Rows[index].Groups[0], byStage.Rows[index].Values[0]
		stages[index].Name = cmp.Or(group.Label, named(names, group.Value))
		if value != nil {
			stages[index].Count = value.IntPart()
		}
	}
	return stages, err
}

type teamLoad struct {
	TeamID     *string `json:"team_id"`
	Team       *string `json:"team"`
	Open       int     `json:"open"`
	Unassigned int     `json:"unassigned"`
	levels
	Oldest int64 `json:"oldest_hours"`
	since  time.Time
}

type teamBoard struct {
	Teams []*teamLoad `json:"teams"`
}

func byTeam(ctx context.Context, view *dashboard.View, _ map[string]any) (any, error) {
	loads, err := teamLoads(ctx, view)
	return &teamBoard{loads}, err
}

func teamLoads(ctx context.Context, view *dashboard.View) ([]*teamLoad, error) {
	ids, err := visible(ctx, openTickets(view), mostOpen)
	if err != nil {
		return nil, err
	}
	rows, err := rowsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	known, err := worstDeadlines(ctx)
	if err != nil {
		return nil, err
	}
	names, err := teamNames(ctx, referenced(rows, func(found *row) *string { return found.team }))
	return loadsOf(rows, known, names, view.Now), err
}

func loadsOf(rows map[string]*row, known deadlines, names map[string]string, now time.Time) []*teamLoad {
	teams := map[string]*teamLoad{}
	for id, found := range rows {
		key := ""
		if found.team != nil {
			key = *found.team
		}
		load := teams[key]
		if load == nil {
			load = &teamLoad{TeamID: found.team, Team: named(names, found.team), since: found.at}
			teams[key] = load
		}
		load.Open++
		if found.owner == nil {
			load.Unassigned++
		}
		load.add(known[id])
		if found.at.Before(load.since) {
			load.since = found.at
		}
	}
	loads := []*teamLoad{}
	for _, key := range slices.Sorted(maps.Keys(teams)) {
		teams[key].Oldest = age(now, teams[key].since, time.Hour)
		loads = append(loads, teams[key])
	}
	slices.SortStableFunc(loads, func(left, right *teamLoad) int {
		return cmp.Or(cmp.Compare(right.Breached, left.Breached), cmp.Compare(right.Critical, left.Critical), cmp.Compare(right.Open, left.Open))
	})
	return loads
}

const (
	usualAttention = 10
	fewestShown    = 3
	mostShown      = 30
	widening       = 3
)

func attentionLimit(settings *dashboard.Settings) int {
	return int(settings.Integer("limit", usualAttention, fewestShown, mostShown))
}

type attentionItem struct {
	Number   int64   `json:"number"`
	Subject  string  `json:"subject"`
	Channel  string  `json:"channel"`
	Kind     string  `json:"kind"`
	Company  *string `json:"organization"`
	Service  *string `json:"service"`
	Team     *string `json:"team"`
	Owner    *string `json:"owner"`
	Stage    *string `json:"stage"`
	Priority *string `json:"priority"`
	deadline
	Blocked int64 `json:"blocked_by"`
	Hours   int64 `json:"age_hours"`
	Minutes int64 `json:"age_minutes"`
}

type attentionBoard struct {
	Items []attentionItem `json:"items"`
}

func attention(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
	settings := dashboard.ReadSettings(written)
	limit := attentionLimit(settings)
	if _, problems := settings.Finish(); len(problems) > 0 {
		return nil, problems.Failure("invalid widget settings")
	}
	known, err := worstDeadlines(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := mostUrgent(ctx, openTickets(view), known, limit)
	if err != nil {
		return nil, err
	}
	rows, err := rowsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	return attentionItems(ctx, view.Now, ids, rows, known)
}

func mostUrgent(ctx context.Context, conditions []query.Filter, known deadlines, limit int) ([]string, error) {
	shown, err := among(ctx, conditions, slices.Sorted(maps.Keys(known)))
	if err != nil {
		return nil, err
	}
	slices.SortFunc(shown, func(left, right string) int { return compareClocks(known[left], known[right]) })
	if shown = shown[:min(len(shown), limit)]; len(shown) == limit {
		return shown, nil
	}
	others, err := visible(ctx, conditions, limit*widening)
	for _, id := range others {
		if len(shown) < limit && !slices.Contains(shown, id) {
			shown = append(shown, id)
		}
	}
	return shown, err
}

type directory struct {
	companies map[string]string
	services  map[string]string
	teams     map[string]string
	owners    map[string]string
	stages    map[string]string
	blocked   map[string]int64
}

func directoryOf(ctx context.Context, ids []string, rows map[string]*row) (known directory, err error) {
	if known.blocked, err = openChildren(ctx, ids); err != nil {
		return known, err
	}
	if known.teams, err = teamNames(ctx, referenced(rows, func(found *row) *string { return found.team })); err != nil {
		return known, err
	}
	if known.owners, err = ownerNames(ctx, referenced(rows, func(found *row) *string { return found.owner })); err != nil {
		return known, err
	}
	if known.companies, err = companyNames(ctx, rows); err != nil {
		return known, err
	}
	if known.stages, err = stageNames(ctx, rows); err != nil {
		return known, err
	}
	known.services = map[string]string{}
	for _, id := range referenced(rows, func(found *row) *string { return found.service }) {
		var service *services.Service
		if service, err = desk.ServiceOf(ctx, id); err != nil {
			return known, err
		}
		if service != nil {
			known.services[id] = service.Name
		}
	}
	return known, nil
}

func attentionItems(ctx context.Context, now time.Time, ids []string, rows map[string]*row, known deadlines) (*attentionBoard, error) {
	names, err := directoryOf(ctx, ids, rows)
	board := &attentionBoard{Items: []attentionItem{}}
	for _, id := range ids {
		found := rows[id]
		if found == nil {
			continue
		}
		board.Items = append(board.Items, attentionItem{
			Number: found.number, Subject: found.subject, Channel: found.channel, Kind: found.kind, Priority: found.priority,
			Company: named(names.companies, found.company), Service: named(names.services, found.service), Team: named(names.teams, found.team),
			Owner: named(names.owners, found.owner), Stage: named(names.stages, found.stage), deadline: deadlineOf(known[id]), Blocked: names.blocked[id],
			Hours: age(now, found.at, time.Hour), Minutes: age(now, found.at, time.Minute),
		})
	}
	return board, err
}
