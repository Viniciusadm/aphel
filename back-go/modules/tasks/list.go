package tasks

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/module"
	"aphel/payload"
	"aphel/period"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

const (
	mostInInbox    = 500
	mostInCalendar = 1000
	longestRange   = 62 * 24 * time.Hour
	dealsAtOnce    = 100
	dealAmount     = "amount"
)

type listQuery struct {
	RecordType *string `query:"record_type"`
	RecordID   *string `query:"record_id"`
	MyOpen     *bool   `query:"my_open"`
}

func subjectOf(ctx context.Context, wanted listQuery) (*change.Ref, error) {
	if wanted.RecordType == nil && wanted.RecordID == nil {
		return nil, nil
	}
	if wanted.RecordType == nil || wanted.RecordID == nil {
		return nil, fault.New(fault.Validation, "", "record_type and record_id must be sent together")
	}
	subject, err := files.ParseRecord(*wanted.RecordType, *wanted.RecordID)
	if err != nil {
		return nil, err
	}
	readable, err := files.CanRead(ctx, subject)
	if err == nil && !readable {
		err = fault.New(fault.Forbidden, access.CodePermissionDenied, "missing permission to access "+subject.Type+" records")
	}
	return &subject, err
}

func list(ctx context.Context, wanted listQuery, filter *query.Query) ([]record.Values, int, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, 0, err
	}
	if err := scope.Require(crm.ReadTasks); err != nil {
		return nil, 0, err
	}
	subject, err := subjectOf(ctx, wanted)
	if err != nil {
		return nil, 0, err
	}
	var kept []query.Node
	if subject != nil {
		kept = append(kept, relatedTo(*subject))
	}
	if wanted.MyOpen != nil && *wanted.MyOpen {
		kept = append(kept, query.Matching("{record}.owner_id = ? AND {record}.status = ?", scope.UserID, string(open)))
		if len(filter.Sort) == 0 {
			set, err := fields.Visible(ctx, entity)
			if err != nil {
				return nil, 0, err
			}
			if filter.Sort = query.ParseSort("due_at,created_at"); set.Hides(dueField) {
				filter.Sort = query.ParseSort("created_at")
			}
		}
	}
	plan, err := query.Prepare(ctx, entity, filter)
	if err != nil {
		return nil, 0, err
	}
	plan.Filter = append(plan.Filter, kept...)
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, 0, err
	}
	ids, total, err := plan.Run(ctx, db)
	if err != nil {
		return nil, 0, err
	}
	items, err := records.Listed(ctx, entity, ids)
	return items, total, err
}

type inboxQuery struct {
	Owner  *string `query:"owner"`
	TeamID *string `query:"team_id"`
	Sort   *string `query:"sort"`
}

type linkedDeal struct {
	ID       string  `json:"deal_id"`
	Title    string  `json:"title"`
	Amount   *string `json:"amount"`
	Currency string  `json:"currency"`
	value    *decimal.Decimal
}

type inboxItem struct {
	*activity
	deal *linkedDeal
}

type inboxGroup struct {
	Key   string          `json:"key"`
	Items []record.Values `json:"items"`
}

type inbox struct {
	Timezone string       `json:"timezone"`
	Total    int          `json:"total"`
	Cut      bool         `json:"truncated"`
	Amounts  bool         `json:"deal_amounts_visible"`
	Groups   []inboxGroup `json:"groups"`
}

func (q inboxQuery) filter(scope *access.Scope) (*query.Filter, error) {
	var problems fault.Problems
	if !slices.Contains([]string{"", "due", "priority", "value"}, filled(q.Sort)) {
		problems.Check("sort", "must be due, priority or value")
	}
	conditions := []query.Filter{*query.Where(statusField, "eq", string(open))}
	mine := *query.Where(ownerField, "eq", scope.UserID)
	switch filled(q.Owner) {
	case "", "me":
		conditions = append(conditions, mine)
	case "team":
		var teams []any
		for _, id := range scope.TeamIDs {
			teams = append(teams, id)
		}
		if team := filled(q.TeamID); team != "" {
			teams = []any{team}
		}
		if len(teams) > 0 {
			mine = *query.Where("owner_team", "in", teams)
		}
		conditions = append(conditions, mine)
	case "all":
	default:
		problems.Check("owner", "must be me, team or all")
	}
	return query.And(conditions...), problems.Failure("invalid inbox query")
}

func openInbox(ctx context.Context, wanted inboxQuery) (*inbox, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(crm.ReadTasks); err != nil {
		return nil, err
	}
	filter, err := wanted.filter(scope)
	if err != nil {
		return nil, err
	}
	ids, total, err := query.List(ctx, entity, &query.Query{Filter: filter, Sort: query.ParseSort("due_at,-created_at"), Limit: mostInInbox})
	if err != nil {
		return nil, err
	}
	found, err := load(ctx, ids)
	if err != nil {
		return nil, err
	}
	deals, visible, err := dealsOf(ctx, scope, found)
	if err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	answer := &inbox{Timezone: zone.String(), Total: total, Cut: total > mostInInbox, Amounts: visible}
	now := clock.Now()
	tomorrow := period.StartOfDay(zone, period.LocalDay(now, zone).AddDate(0, 0, 1))
	groups := map[string][]inboxItem{}
	for index := range found {
		one := &found[index]
		key := groupOf(one.due, now, tomorrow)
		groups[key] = append(groups[key], inboxItem{one, deals[one.ID]})
	}
	for _, key := range []string{"overdue", "today", "upcoming", "no_due"} {
		group, err := showGroup(ctx, key, groups[key], filled(wanted.Sort))
		if err != nil {
			return nil, err
		}
		answer.Groups = append(answer.Groups, *group)
	}
	return answer, nil
}

func groupOf(due *time.Time, now, tomorrow time.Time) string {
	switch {
	case due == nil:
		return "no_due"
	case due.Before(now):
		return "overdue"
	case due.Before(tomorrow):
		return "today"
	}
	return "upcoming"
}

func showGroup(ctx context.Context, key string, items []inboxItem, order string) (*inboxGroup, error) {
	slices.SortStableFunc(items, func(left, right inboxItem) int { return left.compare(&right, order) })
	ordered := make([]activity, len(items))
	for index := range items {
		ordered[index] = *items[index].activity
	}
	answers, err := shown(ctx, ordered)
	if err != nil {
		return nil, err
	}
	for index := range answers {
		if answers[index]["linked_deal"] = nil; items[index].deal != nil {
			answers[index]["linked_deal"] = items[index].deal
		}
	}
	return &inboxGroup{key, answers}, nil
}

func (i *inboxItem) byDue(other *inboxItem) int {
	switch {
	case i.due != nil && other.due != nil:
		return i.due.Compare(*other.due)
	case i.due != nil:
		return -1
	case other.due != nil:
		return 1
	}
	return other.created.Compare(i.created)
}

func (i *inboxItem) amount() *decimal.Decimal {
	if i.deal == nil {
		return nil
	}
	return i.deal.value
}

func (i *inboxItem) compare(other *inboxItem, order string) int {
	ranked := 0
	switch order {
	case "priority":
		levels := priority("").Choices()
		ranked = cmp.Compare(slices.Index(levels, other.Priority), slices.Index(levels, i.Priority))
	case "value":
		ranked = compareAmounts(i.amount(), other.amount())
	}
	return cmp.Or(ranked, i.byDue(other))
}

func compareAmounts(left, right *decimal.Decimal) int {
	switch {
	case left != nil && right != nil:
		return right.Cmp(*left)
	case left != nil:
		return -1
	case right != nil:
		return 1
	}
	return 0
}

func dealsOf(ctx context.Context, scope *access.Scope, found []activity) (map[string]*linkedDeal, bool, error) {
	if !scope.Has(crm.ReadDeals) || len(found) == 0 {
		return nil, scope.Has(crm.ReadDeals), nil
	}
	dealEntity, enabled, err := module.EnabledEntity(ctx, crm.Deal)
	if err != nil || !enabled {
		return nil, false, err
	}
	set, err := fields.Visible(ctx, dealEntity)
	if err != nil {
		return nil, false, err
	}
	visible := !set.Hides(dealAmount)
	wanted := map[string][]string{}
	var ids []string
	for index := range found {
		for _, subject := range found[index].subjects() {
			if subject.Type == crm.Deal {
				wanted[found[index].ID] = append(wanted[found[index].ID], subject.ID)
				ids = append(ids, subject.ID)
			}
		}
	}
	slices.Sort(ids)
	known := map[string]*linkedDeal{}
	for batch := range slices.Chunk(slices.Compact(ids), dealsAtOnce) {
		page := query.ByID(batch...)
		page.Archived, page.Limit = query.WithArchived, dealsAtOnce
		items, _, err := records.Rows(ctx, crm.Deal, page)
		if err != nil {
			return nil, false, err
		}
		for _, item := range items {
			deal := dealFrom(item)
			known[deal.ID] = deal
		}
	}
	chosen := make(map[string]*linkedDeal, len(wanted))
	for index := range found {
		one := &found[index]
		primary := one.Record != nil && one.Record.Type == crm.Deal
		if chosen[one.ID] = bestDeal(wanted[one.ID], known, primary); chosen[one.ID] == nil {
			delete(chosen, one.ID)
		}
	}
	return chosen, visible, nil
}

func dealFrom(item record.Values) *linkedDeal {
	deal := &linkedDeal{ID: written(item, "id"), Title: written(item, titleField), Currency: written(item, "currency")}
	var amount decimal.Decimal
	switch value := item[dealAmount].(type) {
	case nil:
		return deal
	case string:
		amount, _ = decimal.NewFromString(value)
	default:
		amount, _ = number(value)
	}
	shown := amount.RoundBank(2).StringFixed(2)
	deal.Amount, deal.value = &shown, &amount
	return deal
}

func bestDeal(ids []string, known map[string]*linkedDeal, primary bool) *linkedDeal {
	if primary && known[ids[0]] != nil {
		return known[ids[0]]
	}
	var best *linkedDeal
	for _, id := range ids {
		deal := known[id]
		if deal != nil && (best == nil || cmp.Or(compareAmounts(deal.value, best.value), strings.Compare(deal.ID, best.ID)) < 0) {
			best = deal
		}
	}
	return best
}

func dueWithin(from, to string, kind *string) (*query.Filter, error) {
	var problems fault.Problems
	read := func(written, name string) (time.Time, bool) {
		moment, problem := payload.ParseMoment(strings.TrimSpace(written))
		if problem != "" {
			problems.Check(name, mustBeInstant)
		}
		return moment, problem == ""
	}
	start, first := read(from, "from")
	end, second := read(to, "to")
	if kind != nil && !slices.Contains(status("").Choices(), strings.TrimSpace(*kind)) {
		problems.Check(statusField, "must be open, done or canceled")
	}
	switch {
	case !first || !second:
	case !end.After(start):
		problems.Check("to", "must be after from")
	case end.Sub(start) > longestRange:
		problems.Check("to", "the range must have at most 62 days")
	}
	return query.And(*query.Where(dueField, "gte", clock.Text(start)), *query.Where(dueField, "lt", clock.Text(end))), problems.Failure("invalid calendar range")
}
