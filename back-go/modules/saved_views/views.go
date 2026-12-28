package saved_views

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	contract "aphel/contracts/views"
	"aphel/crud"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
)

const (
	viewKind    = "saved_view"
	cleanupKind = "saved_views.view"

	invalidView   = "invalid view"
	longestName   = 140
	mostColumns   = 100
	widestSetting = 16 * 1024

	audienceProblem = "must be private, team or organization"
	typeProblem     = "must be table, kanban or calendar"
	columnUnknown   = "is not a known field"
	columnRepeated  = "is duplicated"
)

type CreateRequest struct {
	Name       string              `json:"name"`
	Visibility string              `json:"visibility,default"`
	TeamID     *string             `json:"team_id"`
	Type       string              `json:"view_type,default"`
	Filter     *query.Filter       `json:"filter"`
	Sort       []query.SortRequest `json:"sort,default"`
	Columns    []string            `json:"columns,default"`
	Settings   any                 `json:"settings,default"`
	Default    bool                `json:"is_default,default"`
}

func (r *CreateRequest) Defaults() {
	r.Visibility, r.Type = string(contract.Private), string(contract.Table)
}

type UpdateRequest struct {
	Name       *string                        `json:"name"`
	Visibility *string                        `json:"visibility"`
	TeamID     payload.Optional[string]       `json:"team_id"`
	Type       *string                        `json:"view_type"`
	Filter     payload.Optional[query.Filter] `json:"filter"`
	Sort       *[]query.SortRequest           `json:"sort"`
	Columns    *[]string                      `json:"columns"`
	Settings   *any                           `json:"settings"`
	Default    *bool                          `json:"is_default"`
}

var resource = &crud.Resource[View]{
	Table: views, Type: viewKind, Event: viewKind, Save: onlyDefault,
	Payload: func(view *View) any {
		return map[string]any{"record_type": view.RecordType, "name": view.Name, "visibility": view.Visibility}
	},
}

func missing() error { return fault.New(fault.NotFound, "view_not_found", "view was not found") }

func readable(ctx context.Context, kind string) (*access.Scope, *record.Entity, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	return scope, entity, scope.Require(entity.Read)
}

func (v *View) ownedBy(scope *access.Scope) bool {
	return v.OwnerID != nil && *v.OwnerID == scope.UserID
}

func (v *View) visibleTo(scope *access.Scope) bool {
	switch v.Visibility {
	case contract.Organization:
		return true
	case contract.Team:
		return v.ownedBy(scope) || v.TeamID != nil && slices.Contains(scope.TeamIDs, *v.TeamID)
	}
	return v.ownedBy(scope)
}

func (v *View) editableBy(scope *access.Scope) bool {
	return scope.Has(access.SettingsManage) || v.ownedBy(scope) && v.Visibility != contract.Organization
}

func (v *View) sharableBy(scope *access.Scope) bool {
	manages := scope.Has(access.SettingsManage)
	switch v.Visibility {
	case contract.Organization:
		return manages
	case contract.Team:
		return !v.Default && v.TeamID != nil && (manages || slices.Contains(scope.TeamIDs, *v.TeamID))
	}
	return !v.Default
}

func denied(message string) error {
	return fault.New(fault.Forbidden, access.CodePermissionDenied, message)
}

func (v *View) shown(scope *access.Scope, chosen string) *View {
	v.Chosen, v.Editable = chosen == v.ID, v.editableBy(scope)
	return v
}

func (v *View) answered(ctx context.Context, scope *access.Scope) (*View, error) {
	chosen, err := chosenBy(ctx, scope, v.RecordType)
	return v.shown(scope, chosen), err
}

func list(ctx context.Context, kind string) ([]View, error) {
	scope, entity, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	chosen, err := chosenBy(ctx, scope, entity.Type)
	if err != nil {
		return nil, err
	}
	found, err := visibleOf(ctx, scope, entity.Type)
	for index := range found {
		found[index].shown(scope, chosen)
	}
	return found, err
}

func require(ctx context.Context, kind, written string) (*access.Scope, *record.Entity, *View, error) {
	scope, entity, err := readable(ctx, kind)
	if err != nil {
		return nil, nil, nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, nil, nil, missing()
	}
	view, err := find(ctx, id)
	if err == nil && (view == nil || view.RecordType != entity.Type || !view.visibleTo(scope)) {
		err = missing()
	}
	return scope, entity, view, err
}

func editable(ctx context.Context, kind, id string) (*access.Scope, *record.Entity, *View, error) {
	scope, entity, view, err := require(ctx, kind, id)
	if err == nil && !view.editableBy(scope) {
		err = denied("only the owner or someone with settings.manage can change this view")
	}
	return scope, entity, view, err
}

func audienceOf(written string, problems *fault.Problems) contract.Visibility {
	known := contract.Visibility(strings.TrimSpace(written))
	if !slices.Contains(known.Choices(), string(known)) {
		problems.Check("visibility", audienceProblem)
	}
	return known
}

func typeOf(written string, problems *fault.Problems) contract.Type {
	known := contract.Type(strings.TrimSpace(written))
	if !slices.Contains(known.Choices(), string(known)) {
		problems.Check("view_type", typeProblem)
	}
	return known
}

func teamOf(written *string, problems *fault.Problems) *string {
	if written == nil || strings.TrimSpace(*written) == "" {
		return nil
	}
	id, valid := clock.ParseID(*written)
	if !valid {
		problems.Check("team_id", "must be a valid id")
		return nil
	}
	return &id
}

func settingsOf(written any, problems *fault.Problems) (map[string]any, error) {
	if written == nil {
		return map[string]any{}, nil
	}
	chosen, valid := written.(map[string]any)
	if !valid {
		problems.Check("settings", "must be an object")
		return nil, nil
	}
	content, err := payload.Encode(chosen)
	if len(content) > widestSetting {
		problems.Check("settings", fmt.Sprintf("must have at most %d bytes", widestSetting))
	}
	return chosen, err
}

func create(ctx context.Context, kind string, request CreateRequest) (*View, error) {
	scope, entity, err := readable(ctx, kind)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	view := &View{
		ID: clock.NewID(), RecordType: entity.Type, Name: strings.TrimSpace(request.Name), OwnerID: &scope.UserID, Filter: request.Filter,
		Sort: query.SortsOf(request.Sort), Columns: append([]string{}, request.Columns...), Default: request.Default,
	}
	view.Visibility, view.Type = audienceOf(request.Visibility, &problems), typeOf(request.Type, &problems)
	readableSoFar := len(problems) == 0
	view.TeamID = teamOf(request.TeamID, &problems)
	if view.Settings, err = settingsOf(request.Settings, &problems); err != nil {
		return nil, err
	}
	if !readableSoFar || view.Settings == nil || slices.ContainsFunc(problems, func(known fault.Violation) bool { return known.Field == "settings" }) {
		return nil, fields.QueryFailure(invalidView, problems)
	}
	if err := view.check(ctx, scope, entity, problems); err != nil {
		return nil, err
	}
	positions, err := nextPositions(ctx, entity.Type)
	if err != nil {
		return nil, err
	}
	view.Position = positions[entity.Type]
	if err := resource.Create(ctx, view); err != nil {
		return nil, err
	}
	return view.shown(scope, ""), nil
}

func update(ctx context.Context, kind, id string, expected *time.Time, request UpdateRequest) (*View, error) {
	scope, entity, current, err := editable(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	next := *current
	problems, err := next.apply(&request)
	if err != nil {
		return nil, err
	}
	if err := next.check(ctx, scope, entity, problems); err != nil {
		return nil, err
	}
	if len(views.Changes(current, &next)) == 0 {
		return current.answered(ctx, scope)
	}
	if err := resource.Update(ctx, current, &next); err != nil {
		return nil, err
	}
	return next.answered(ctx, scope)
}

func (v *View) apply(request *UpdateRequest) (problems fault.Problems, err error) {
	if request.Name != nil {
		v.Name = strings.TrimSpace(*request.Name)
	}
	if request.Visibility != nil {
		if chosen, known := audienceOf(*request.Visibility, &problems), len(problems); known == 0 {
			v.Visibility = chosen
		}
	}
	if request.TeamID.Set {
		v.TeamID = teamOf(request.TeamID.Value, &problems)
	}
	if request.Type != nil {
		if before, chosen := len(problems), typeOf(*request.Type, &problems); len(problems) == before {
			v.Type = chosen
		}
	}
	if request.Filter.Set {
		v.Filter = request.Filter.Value
	}
	if request.Sort != nil {
		v.Sort = query.SortsOf(*request.Sort)
	}
	if request.Columns != nil {
		v.Columns = append([]string{}, *request.Columns...)
	}
	if request.Settings != nil {
		var chosen map[string]any
		if chosen, err = settingsOf(*request.Settings, &problems); chosen != nil {
			v.Settings = chosen
		}
	}
	if request.Default != nil {
		v.Default = *request.Default
	}
	return problems, err
}

func nameProblem(name string) string {
	if length := utf8.RuneCountInString(name); length > 0 && length <= longestName {
		return ""
	}
	return fmt.Sprintf("must have between 1 and %d characters", longestName)
}

func (v *View) check(ctx context.Context, scope *access.Scope, entity *record.Entity, problems fault.Problems) error {
	if problem := nameProblem(v.Name); problem != "" {
		problems.Check("name", problem)
	}
	if err := v.checkTeam(ctx, &problems); err != nil {
		return err
	}
	if v.Default && v.Visibility != contract.Organization {
		problems.Check("is_default", "only organization views can be the default of the organization")
	}
	found, err := query.Check(ctx, entity, v.Filter, v.Sort)
	if err != nil {
		return err
	}
	set, err := fields.VisibleTo(ctx, scope, entity)
	if err != nil {
		return err
	}
	problems = append(problems, found...)
	if len(v.Columns) > mostColumns {
		problems.Check("columns", fmt.Sprintf("at most %d columns are allowed", mostColumns))
	}
	for index, column := range v.Columns {
		path := "columns." + strconv.Itoa(index)
		switch {
		case set.Hides(column):
			problems.Check(path, fields.NotAccessible)
		case set.Active(column) == nil:
			problems.Check(path, columnUnknown)
		case slices.Contains(v.Columns[:index], column):
			problems.Check(path, columnRepeated)
		}
	}
	if err := fields.QueryFailure(invalidView, problems); err != nil {
		return err
	}
	if !v.sharableBy(scope) {
		return denied("missing permission to share this view with this audience")
	}
	return nil
}

func (v *View) checkTeam(ctx context.Context, problems *fault.Problems) error {
	switch {
	case v.Visibility != contract.Team:
		if v.TeamID != nil {
			problems.Check("team_id", "is only accepted by team views")
		}
	case v.TeamID == nil:
		problems.Check("team_id", "is required for team views")
	default:
		known, err := teamExists(ctx, *v.TeamID)
		if err != nil {
			return err
		}
		if !known {
			problems.Check("team_id", "team was not found")
		}
	}
	return nil
}

func remove(ctx context.Context, kind, id string) error {
	_, _, view, err := editable(ctx, kind, id)
	if err != nil {
		return err
	}
	return resource.Act(ctx, "deleted", view, views.Changes(view, nil), dropped)
}

func setDefault(ctx context.Context, kind, id string) (*View, error) {
	scope, _, view, err := require(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	return view.shown(scope, view.ID), choose(ctx, scope, view)
}

func clearDefault(ctx context.Context, kind, id string) error {
	scope, _, view, err := require(ctx, kind, id)
	if err != nil {
		return err
	}
	return forget(ctx, scope, view)
}
