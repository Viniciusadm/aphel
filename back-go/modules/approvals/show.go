package approvals

import (
	"context"
	"maps"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/approvals"
	"aphel/contracts/workflow"
	"aphel/files"
	"aphel/module"
	"aphel/records"
)

type shownApprover struct {
	UserID    string        `json:"user_id"`
	Name      string        `json:"display_name"`
	Decision  *decision     `json:"decision"`
	Comment   *string       `json:"comment"`
	DecidedAt *clock.Moment `json:"decided_at"`
}

type shownStep struct {
	Position  int             `json:"position"`
	Name      *string         `json:"name"`
	Kind      approverKind    `json:"approver_kind"`
	Rule      rule            `json:"rule"`
	State     string          `json:"state"`
	Approvers []shownApprover `json:"approvers"`
}

type shownRequest struct {
	ID          string           `json:"id"`
	PolicyID    *string          `json:"policy_id"`
	PolicyKey   *string          `json:"policy_key"`
	PolicyName  string           `json:"policy_name"`
	RecordType  string           `json:"record_type"`
	RecordID    string           `json:"record_id"`
	Title       *string          `json:"record_title"`
	Moment      approvals.Moment `json:"moment"`
	TargetID    *string          `json:"target_id"`
	TargetName  *string          `json:"target_name"`
	Status      approvals.Status `json:"status"`
	Step        int              `json:"current_step"`
	Steps       []shownStep      `json:"steps"`
	Locked      []string         `json:"locked_fields"`
	Comment     *string          `json:"comment"`
	RequestedBy *files.User      `json:"requested_by"`
	RequestedAt clock.Moment     `json:"requested_at"`
	DueAt       *clock.Moment    `json:"due_at"`
	Overdue     bool             `json:"is_overdue"`
	ResolvedAt  *clock.Moment    `json:"resolved_at"`
	ResolvedBy  *files.User      `json:"resolved_by"`
	Resolution  *string          `json:"resolution_comment"`
	ConsumedAt  *clock.Moment    `json:"consumed_at"`
	CanDecide   bool             `json:"can_decide"`
	CanCancel   bool             `json:"can_cancel"`
}

const (
	waiting   = "waiting"
	active    = "active"
	concluded = "approved"
	refused   = "rejected"
	skipped   = "skipped"
)

func (r *request) state(step int, wasRejected bool) string {
	switch {
	case step < r.Step:
		return concluded
	case step > r.Step && r.Status == approvals.Pending:
		return waiting
	case step > r.Step:
		return skipped
	case r.Status == approvals.Pending:
		return active
	case r.Status == approvals.Approved:
		return concluded
	case r.Status == approvals.Rejected && wasRejected:
		return refused
	}
	return skipped
}

func (r *request) shownSteps(names map[string]string) []shownStep {
	steps := make([]shownStep, len(r.Steps))
	for index, taken := range r.Steps {
		shown, wasRejected := shownStep{Position: taken.Position, Name: taken.Name, Kind: taken.Kind, Rule: taken.Rule, Approvers: []shownApprover{}}, false
		for _, known := range r.Approvers {
			if known.Step != taken.Position {
				continue
			}
			wasRejected = wasRejected || known.Decision != nil && *known.Decision == rejected
			shown.Approvers = append(shown.Approvers, shownApprover{known.UserID, names[known.UserID], known.Decision, known.Comment, known.DecidedAt})
		}
		shown.State = r.state(taken.Position, wasRejected)
		steps[index] = shown
	}
	return steps
}

type surrounding struct {
	names, stages map[string]string
	titles        map[change.Ref]string
}

func elevated(ctx context.Context) (context.Context, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	whole := access.NewFullScope(scope.UserID, access.SystemRole)
	whole.TeamIDs, whole.Modules, whole.Extension = scope.TeamIDs, scope.Modules, scope.Extension
	return access.With(ctx, whole), nil
}

func stageNames(ctx context.Context, ids []string) (map[string]string, error) {
	catalog, enabled, err := module.Provider[workflow.Catalog](ctx)
	if err != nil || !enabled || len(ids) == 0 {
		return nil, err
	}
	return catalog.StageNames(ctx, ids)
}

func surroundings(ctx context.Context, listed []request) (*surrounding, error) {
	users, kinds := map[string]bool{}, map[string][]string{}
	var stages []string
	for index := range listed {
		one := &listed[index]
		for _, user := range []*string{one.RequestedBy, one.ResolvedBy} {
			if user != nil {
				users[*user] = true
			}
		}
		for _, known := range one.Approvers {
			users[known.UserID] = true
		}
		kinds[one.RecordType] = append(kinds[one.RecordType], one.RecordID)
		if one.Moment == approvals.StageChange && one.TargetID != nil {
			stages = append(stages, *one.TargetID)
		}
	}
	around := &surrounding{titles: map[change.Ref]string{}}
	var err error
	if around.names, err = userNames(ctx, slices.Sorted(maps.Keys(users))); err != nil {
		return nil, err
	}
	if around.stages, err = stageNames(ctx, stages); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	ctx, err = elevated(ctx)
	if err != nil {
		return nil, err
	}
	for _, kind := range slices.Sorted(maps.Keys(kinds)) {
		entity := registry.Find(kind)
		if entity == nil {
			continue
		}
		titles, err := records.Titles(ctx, entity, kinds[kind])
		if err != nil {
			return nil, err
		}
		for id, title := range titles {
			around.titles[change.Ref{Type: kind, ID: id}] = title
		}
	}
	return around, nil
}

func (c *surrounding) user(id *string) *files.User {
	if id == nil {
		return nil
	}
	return &files.User{ID: *id, Name: c.names[*id]}
}

func among[K comparable](known map[K]string, key K) *string {
	if found, exists := known[key]; exists {
		return &found
	}
	return nil
}

func show(ctx context.Context, listed []request) ([]shownRequest, error) {
	shown := make([]shownRequest, len(listed))
	if len(listed) == 0 {
		return shown, nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	around, err := surroundings(ctx, listed)
	if err != nil {
		return nil, err
	}
	now := clock.Now()
	for index := range listed {
		one := &listed[index]
		pending := one.Status == approvals.Pending
		shown[index] = shownRequest{
			ID: one.ID, PolicyID: one.PolicyID, PolicyKey: one.PolicyKey, PolicyName: one.PolicyName, RecordType: one.RecordType, RecordID: one.RecordID,
			Title: among(around.titles, one.subject()), Moment: one.Moment, TargetID: one.TargetID, Status: one.Status, Step: one.Step, Steps: one.shownSteps(around.names),
			Locked: append([]string{}, one.Locked...), Comment: one.Comment, RequestedBy: around.user(one.RequestedBy), RequestedAt: one.RequestedAt, DueAt: one.DueAt,
			Overdue: pending && one.DueAt != nil && one.DueAt.Before(now), ResolvedAt: one.ResolvedAt, ResolvedBy: around.user(one.ResolvedBy), Resolution: one.Resolution,
			ConsumedAt: one.ConsumedAt, CanDecide: one.awaits(scope.UserID), CanCancel: pending && (scope.Has(manage) || one.requestedBy(scope.UserID)),
		}
		if one.TargetID != nil {
			shown[index].TargetName = among(around.stages, *one.TargetID)
		}
	}
	return shown, nil
}

func showOne(ctx context.Context, known *request) (*shownRequest, error) {
	shown, err := show(ctx, []request{*known})
	if err != nil {
		return nil, err
	}
	return &shown[0], nil
}
