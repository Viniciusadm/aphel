package boards

import (
	"cmp"
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/dashboard"
	"aphel/contracts/sla"
	"aphel/contracts/tickets"
	"aphel/module"
	"aphel/modules/tickets/desk"
	"aphel/query"
	"aphel/records"
)

const (
	category   = "service_desk"
	mostOpen   = 2_000
	mostClocks = 1_000
	mostStages = 50
)

var permissions = []access.Permission{tickets.Read}

func openTickets(view *dashboard.View) []query.Filter {
	conditions := []query.Filter{*query.Where("resolved_at", query.IsEmpty, nil), *query.Where("closed_at", query.IsEmpty, nil)}
	switch {
	case view.Subject == nil:
		return conditions
	case view.Subject.Kind == dashboard.TeamSubject:
		return append(conditions, *query.Where("team_id", query.Eq, view.Subject.ID))
	}
	return append(conditions, *query.Where("owner_id", query.Eq, view.Subject.ID))
}

func visible(ctx context.Context, conditions []query.Filter, limit int) ([]string, error) {
	entity, _, err := module.EnabledEntity(ctx, tickets.Ticket)
	if err != nil {
		return nil, err
	}
	found, _, err := query.List(ctx, entity, &query.Query{Filter: query.And(conditions...), Sort: query.ParseSort("number"), Limit: limit})
	return found, err
}

func among(ctx context.Context, conditions []query.Filter, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	wanted := make([]any, len(ids))
	for index, id := range ids {
		wanted[index] = id
	}
	return visible(ctx, append(conditions[:len(conditions):len(conditions)], *query.Where("id", query.In, wanted)), mostOpen)
}

type deadlines map[string]*sla.Clock

func compareClocks(left, right *sla.Clock) int {
	return cmp.Or(cmp.Compare(sla.Rank(right.Level), sla.Rank(left.Level)), left.DueAt.Compare(right.DueAt), cmp.Compare(left.RecordID, right.RecordID))
}

func worstDeadlines(ctx context.Context) (deadlines, error) {
	reader, found, err := module.Provider[sla.Reader](ctx)
	if err != nil || !found {
		return nil, err
	}
	running, err := reader.Running(ctx, tickets.Ticket, mostClocks)
	return worst(running), err
}

func worst(running []sla.Clock) deadlines {
	known := deadlines{}
	for index := range running {
		clock := &running[index]
		if current := known[clock.RecordID]; current == nil || compareClocks(clock, current) < 0 {
			known[clock.RecordID] = clock
		}
	}
	return known
}

type levels struct {
	Breached int `json:"breached"`
	Critical int `json:"critical"`
	Warning  int `json:"warning"`
}

func (l *levels) add(clock *sla.Clock) {
	if clock == nil {
		return
	}
	switch clock.Level {
	case sla.Breached:
		l.Breached++
	case sla.Critical:
		l.Critical++
	case sla.Warning:
		l.Warning++
	}
}

func companyNames(ctx context.Context, rows map[string]*row) (map[string]string, error) {
	ids := referenced(rows, func(found *row) *string { return found.company })
	_, enabled, err := module.EnabledEntity(ctx, crm.Company)
	if err != nil || !enabled || len(ids) == 0 {
		return nil, err
	}
	labels, err := records.Labels(ctx, crm.Company, ids)
	names := make(map[string]string, len(labels))
	for id, label := range labels {
		if name := label.Display(); name != nil {
			names[id] = *name
		}
	}
	return names, err
}

func referenced(rows map[string]*row, of func(found *row) *string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, found := range rows {
		if id := of(found); id != nil && !seen[*id] {
			seen[*id] = true
			ids = append(ids, *id)
		}
	}
	return ids
}

func named(names map[string]string, id *string) *string {
	if id == nil {
		return nil
	}
	if name, known := names[*id]; known {
		return &name
	}
	return nil
}

func stageNames(ctx context.Context, rows map[string]*row) (map[string]string, error) {
	return desk.StageNames(ctx, referenced(rows, func(found *row) *string { return found.stage }))
}

func age(now, since time.Time, unit time.Duration) int64 { return max(0, int64(now.Sub(since)/unit)) }

type deadline struct {
	Level  *string       `json:"level"`
	DueAt  *clock.Moment `json:"due_at"`
	Paused bool          `json:"paused"`
}

func deadlineOf(running *sla.Clock) deadline {
	if running == nil {
		return deadline{}
	}
	return deadline{&running.Level, &clock.Moment{Time: running.DueAt}, running.Paused}
}
