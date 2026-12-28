package boards

import (
	"context"
	"slices"
	"time"

	"aphel/access"
	"aphel/contracts/dashboard"
	"aphel/contracts/tickets"
	"aphel/query"
)

var pending = &dashboard.Source{
	Key: "tickets.pending", Collection: "pending", Available: func(scope *access.Scope) bool { return scope.Has(tickets.Read) }, Data: pendingTickets,
}

type pendingItem struct {
	ID        string  `json:"id"`
	Number    int64   `json:"number"`
	Subject   string  `json:"subject"`
	Priority  *string `json:"priority"`
	Stage     *string `json:"stage"`
	CompanyID *string `json:"organization_id"`
	Kind      string  `json:"kind"`
	Company   *string `json:"organization"`
	deadline
	Minutes int64 `json:"age_minutes"`
}

type pendingBoard struct {
	Mine bool `json:"mine"`
	Open struct {
		Count int           `json:"count"`
		Items []pendingItem `json:"items"`
	} `json:"open"`
}

func pendingTickets(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
	settings := dashboard.ReadSettings(written)
	settings.Integer("stale_days", 14, 1, 365)
	onlyMine, limit := settings.Boolean("only_mine", true), int(settings.Integer("limit", 5, 1, 20))
	if _, problems := settings.Finish(); len(problems) > 0 {
		return nil, problems.Failure("invalid widget settings")
	}
	board, conditions := &pendingBoard{Mine: onlyMine && view.Subject == nil}, openTickets(view)
	if board.Mine {
		conditions = append(conditions, *query.Where("owner_id", query.Eq, "me"))
	}
	ids, err := visible(ctx, conditions, mostOpen)
	if err != nil {
		return nil, err
	}
	known, err := worstDeadlines(ctx)
	if err != nil {
		return nil, err
	}
	board.Open.Count = len(ids)
	board.Open.Items, err = pendingItems(ctx, view.Now, urgentFirst(ids, known, limit), known)
	return board, err
}

func urgentFirst(ids []string, known deadlines, limit int) []string {
	slices.SortStableFunc(ids, func(left, right string) int {
		one, other := known[left], known[right]
		switch {
		case one == nil && other == nil:
			return 0
		case one == nil:
			return 1
		case other == nil:
			return -1
		}
		return compareClocks(one, other)
	})
	return ids[:min(len(ids), limit)]
}

func pendingItems(ctx context.Context, now time.Time, ids []string, known deadlines) ([]pendingItem, error) {
	items := []pendingItem{}
	rows, err := rowsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	companies, err := companyNames(ctx, rows)
	if err != nil {
		return nil, err
	}
	stages, err := stageNames(ctx, rows)
	for _, id := range ids {
		if found := rows[id]; found != nil {
			items = append(items, pendingItem{
				ID: id, Number: found.number, Subject: found.subject, Priority: found.priority, Stage: named(stages, found.stage), CompanyID: found.company,
				Kind: found.kind, Company: named(companies, found.company), deadline: deadlineOf(known[id]), Minutes: age(now, found.at, time.Minute),
			})
		}
	}
	return items, err
}
