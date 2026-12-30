package goals

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/period"
	"aphel/query"
	"aphel/tenant"
)

type View struct {
	ID        string       `json:"id"`
	OwnerType OwnerType    `json:"owner_type"`
	UserID    *string      `json:"user_id"`
	TeamID    *string      `json:"team_id"`
	OwnerName *string      `json:"owner_name"`
	Metric    Metric       `json:"metric"`
	Period    Period       `json:"period"`
	StartsOn  clock.Day    `json:"starts_on"`
	EndsOn    clock.Day    `json:"ends_on"`
	Target    string       `json:"target"`
	Credit    CreditMode   `json:"credit_mode"`
	Currency  *string      `json:"currency"`
	CanManage bool         `json:"can_manage"`
	Progress  *Progress    `json:"progress"`
	CreatedBy *string      `json:"created_by"`
	CreatedAt clock.Moment `json:"created_at"`
	UpdatedAt clock.Moment `json:"updated_at"`
}

func today(ctx context.Context) (time.Time, error) {
	zone, err := query.Zone(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return period.LocalDay(clock.Now(), zone), nil
}

type viewer struct {
	allowed  *authority
	currency string
	today    time.Time
}

func viewing(ctx context.Context, allowed *authority) (*viewer, error) {
	currency, err := dashboard.Currency(ctx)
	if err != nil {
		return nil, err
	}
	day, err := today(ctx)
	return &viewer{allowed, currency, day}, err
}

func (v *viewer) view(ctx context.Context, row *goal, measured bool) (*View, error) {
	shown := &View{
		ID: row.ID, OwnerType: row.OwnerType, UserID: row.UserID, TeamID: row.TeamID, OwnerName: row.OwnerName,
		Metric: row.Metric, Period: row.Period, StartsOn: row.StartsOn, EndsOn: row.EndsOn, Target: row.Metric.written(row.target()),
		Credit: row.Credit, CanManage: v.allowed.allows(row), CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if row.Metric == wonAmount {
		shown.Currency = &v.currency
	}
	if !measured {
		return shown, nil
	}
	progress, err := progressOf(ctx, row, v.today)
	shown.Progress = progress
	return shown, err
}

type listing struct {
	OwnerType *OwnerType `json:"owner_type" query:"owner_type"`
	UserID    *string    `json:"user_id" query:"user_id"`
	TeamID    *string    `json:"team_id" query:"team_id"`
	Metric    *Metric    `json:"metric" query:"metric"`
	Period    *Period    `json:"period" query:"period"`
	ActiveOn  *string    `json:"active_on" query:"active_on"`
	Current   *bool      `json:"current" query:"current"`
	Progress  *bool      `json:"progress" query:"progress"`
}

func optionalID(written *string, field string, problems *fault.Problems) *string {
	text := httpapi.Trimmed(written)
	if text == "" {
		return nil
	}
	id, ok := clock.ParseID(text)
	if !ok {
		problems.Check(field, "must be a valid id")
	}
	return &id
}

func (l *listing) filter() (*filter, error) {
	var problems fault.Problems
	read := &filter{ownerType: l.OwnerType, metric: l.Metric, period: l.Period}
	read.userID = optionalID(l.UserID, "user_id", &problems)
	read.teamID = optionalID(l.TeamID, "team_id", &problems)
	if written := httpapi.Trimmed(l.ActiveOn); written != "" {
		day, _ := readDay(written, "active_on", &problems)
		read.activeOn = &day
	}
	return read, problems.Failure("invalid goal filter")
}

func list(ctx context.Context, wanted *listing, offset, limit int) ([]View, int, error) {
	chosen, err := wanted.filter()
	if err != nil {
		return nil, 0, err
	}
	if chosen.allowed, err = authorityOf(ctx); err != nil {
		return nil, 0, err
	}
	reader, err := viewing(ctx, chosen.allowed)
	if err != nil {
		return nil, 0, err
	}
	if chosen.activeOn == nil && wanted.Current != nil && *wanted.Current {
		chosen.activeOn = &clock.Day{Time: reader.today}
	}
	rows, total, err := page(ctx, chosen, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	views := make([]View, len(rows))
	for index := range rows {
		shown, err := reader.view(ctx, &rows[index], wanted.Progress == nil || *wanted.Progress)
		if err != nil {
			return nil, 0, err
		}
		views[index] = *shown
	}
	return views, total, nil
}

func visible(ctx context.Context, allowed *authority, written string) (*goal, error) {
	missing := fault.New(fault.NotFound, "goal_not_found", "goal was not found")
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, missing
	}
	row, err := find(ctx, id)
	if err != nil {
		return nil, err
	}
	if row == nil || !allowed.sees(row) {
		return nil, missing
	}
	return row, nil
}

func show(ctx context.Context, id string) (*View, error) {
	allowed, err := authorityOf(ctx)
	if err != nil {
		return nil, err
	}
	return shown(ctx, allowed, id)
}

func shown(ctx context.Context, allowed *authority, id string) (*View, error) {
	row, err := visible(ctx, allowed, id)
	if err != nil {
		return nil, err
	}
	reader, err := viewing(ctx, allowed)
	if err != nil {
		return nil, err
	}
	return reader.view(ctx, row, true)
}

type createRequest struct {
	_         payload.Strict
	OwnerType OwnerType   `json:"owner_type"`
	UserID    *string     `json:"user_id"`
	TeamID    *string     `json:"team_id"`
	Metric    Metric      `json:"metric"`
	Period    Period      `json:"period"`
	StartsOn  string      `json:"starts_on"`
	Target    any         `json:"target"`
	Credit    *CreditMode `json:"credit_mode"`
}

type updateRequest struct {
	_         payload.Strict
	OwnerType *OwnerType  `json:"owner_type"`
	UserID    *string     `json:"user_id"`
	TeamID    *string     `json:"team_id"`
	Metric    *Metric     `json:"metric"`
	Period    *Period     `json:"period"`
	StartsOn  *string     `json:"starts_on"`
	Target    *any        `json:"target"`
	Credit    *CreditMode `json:"credit_mode"`
}

func (g *goal) assign(kind OwnerType, user, team *string, problems *fault.Problems) {
	g.OwnerType, g.UserID, g.TeamID = kind, nil, nil
	read := func(written *string, field string) *string {
		id, ok := clock.ParseID(httpapi.Trimmed(written))
		if !ok {
			problems.Check(field, "must be a valid id")
		}
		return &id
	}
	switch kind {
	case ofUser:
		g.UserID = read(user, "user_id")
	case ofTeam:
		g.TeamID = read(team, "team_id")
	}
}

func checkMetric(ctx context.Context, metric Metric, problems *fault.Problems) error {
	known, err := available(ctx, metric)
	if err == nil && !known {
		problems.Check("metric", "the module that provides this metric is disabled")
	}
	return err
}

func checkUnique(ctx context.Context, row *goal) error {
	existing, err := duplicate(ctx, row)
	if err != nil || existing == nil || *existing == row.ID {
		return err
	}
	return fault.New(fault.Conflict, "goal_already_exists", "a goal with this owner, metric and period already exists")
}

func create(ctx context.Context, request createRequest) (*View, error) {
	allowed, err := managing(ctx)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	row := &goal{ID: clock.NewID(), Metric: request.Metric, Period: request.Period, Credit: "owner", CreatedBy: &allowed.actor}
	row.assign(request.OwnerType, request.UserID, request.TeamID, &problems)
	if err := checkMetric(ctx, row.Metric, &problems); err != nil {
		return nil, err
	}
	day, _ := readDay(request.StartsOn, "starts_on", &problems)
	row.Target = readTarget(request.Target, row.Metric, &problems)
	if err := problems.Failure(invalid); err != nil {
		return nil, err
	}
	if request.Credit != nil {
		row.Credit = *request.Credit
	}
	row.StartsOn, row.EndsOn = row.Period.bounds(day)
	if err := allowed.checkOwner(ctx, row); err != nil {
		return nil, err
	}
	if err := checkUnique(ctx, row); err != nil {
		return nil, err
	}
	if err := resource.Create(ctx, row); err != nil {
		return nil, err
	}
	return shown(ctx, allowed, row.ID)
}

func (g *goal) apply(ctx context.Context, request *updateRequest) error {
	var problems fault.Problems
	if request.OwnerType != nil {
		g.assign(*request.OwnerType, request.UserID, request.TeamID, &problems)
	}
	if request.Metric != nil && *request.Metric != g.Metric {
		g.Metric = *request.Metric
		if err := checkMetric(ctx, g.Metric, &problems); err != nil {
			return err
		}
	}
	if request.Period != nil {
		g.Period = *request.Period
	}
	if request.Credit != nil {
		g.Credit = *request.Credit
	}
	anchor := g.StartsOn
	if request.StartsOn != nil {
		if day, ok := readDay(*request.StartsOn, "starts_on", &problems); ok {
			anchor = day
		}
	}
	g.StartsOn, g.EndsOn = g.Period.bounds(anchor)
	target := any(g.Target)
	if request.Target != nil {
		target = *request.Target
	}
	g.Target = readTarget(target, g.Metric, &problems)
	return problems.Failure(invalid)
}

func (g *goal) sameOwner(other *goal) bool {
	return g.OwnerType == other.OwnerType && httpapi.Trimmed(g.UserID) == httpapi.Trimmed(other.UserID) && httpapi.Trimmed(g.TeamID) == httpapi.Trimmed(other.TeamID)
}

func manageable(ctx context.Context, id string) (*authority, *goal, error) {
	allowed, err := managing(ctx)
	if err != nil {
		return nil, nil, err
	}
	row, err := visible(ctx, allowed, id)
	if err != nil {
		return nil, nil, err
	}
	return allowed, row, allowed.check(row)
}

func update(ctx context.Context, id string, expected *time.Time, request *updateRequest) (*View, error) {
	allowed, current, err := manageable(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := resource.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	after := *current
	if err := after.apply(ctx, request); err != nil {
		return nil, err
	}
	if len(goals.Changes(current, &after)) > 0 {
		if !after.sameOwner(current) {
			if err := allowed.checkOwner(ctx, &after); err != nil {
				return nil, err
			}
		}
		if err := checkUnique(ctx, &after); err != nil {
			return nil, err
		}
		if err := resource.Update(ctx, current, &after); err != nil {
			return nil, err
		}
	}
	return shown(ctx, allowed, after.ID)
}

func remove(ctx context.Context, id string) error {
	_, row, err := manageable(ctx, id)
	if err != nil {
		return err
	}
	return resource.Delete(ctx, row)
}

func purgeOrphans(ctx context.Context) error {
	ctx = access.With(ctx, access.System())
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		orphans, err := lockOrphans(ctx, tx)
		if err != nil {
			return err
		}
		for index := range orphans {
			if err := discard(ctx, tx, &orphans[index]); err != nil {
				return err
			}
		}
		return nil
	})
}

func discard(ctx context.Context, tx *database.Tx, row *goal) error {
	if err := goals.Delete(ctx, tx, row); err != nil {
		return err
	}
	content := resource.Payload(row).(map[string]any)
	content["reason"] = "owner_removed"
	return change.Record(ctx, tx, change.Mutation{
		Record: &change.Ref{Type: recordType, ID: row.ID}, Type: "goal.deleted", Payload: content,
		Changes: []change.Field{
			{Field: "metric", Old: row.Metric}, {Field: "owner_type", Old: row.OwnerType}, {Field: "period", Old: row.Period},
			{Field: "starts_on", Old: row.StartsOn}, {Field: "target", Old: row.Target},
		},
	})
}
