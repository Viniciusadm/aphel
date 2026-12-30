package reports

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/exports"
	"aphel/contracts/views"
	"aphel/crud"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/period"
	"aphel/query"
	"aphel/record"
)

const (
	reportType         = "reports.report"
	invalidReport      = "invalid report"
	longestName        = 140
	longestDescription = 1000
	longestStem        = 100
	codePeriodRequired = "report_period_required"
)

type Visualization string

func (Visualization) Choices() []string { return []string{"table", "bar", "line", "pie", "number"} }

type createRequest struct {
	Name          string          `json:"name"`
	Description   *string         `json:"description"`
	Visibility    string          `json:"visibility,default"`
	TeamID        *string         `json:"team_id"`
	Visualization Visualization   `json:"visualization,default"`
	Definition    query.Aggregate `json:"definition"`
	Settings      any             `json:"settings,default"`
}

func (r *createRequest) Defaults() { r.Visibility, r.Visualization = string(views.Private), "table" }

type updateRequest struct {
	Name          *string                  `json:"name"`
	Description   payload.Optional[string] `json:"description"`
	Visibility    *string                  `json:"visibility"`
	TeamID        payload.Optional[string] `json:"team_id"`
	Visualization *Visualization           `json:"visualization"`
	Definition    *query.Aggregate         `json:"definition"`
	Settings      *any                     `json:"settings"`
}

var resource = crud.Resource[Report]{Table: reports, Type: reportType, Event: "report", Payload: func(report *Report) any {
	return map[string]any{"record_type": report.RecordType, "name": report.Name, "visibility": report.Visibility, "visualization": report.Visualization}
}}

func missing() error { return fault.New(fault.NotFound, "report_not_found", "report was not found") }

func denied(message string) error {
	return fault.New(fault.Forbidden, access.CodePermissionDenied, message)
}

func (r *Report) audience() views.Audience {
	return views.Audience{Visibility: r.Visibility, OwnerID: r.OwnerID, TeamID: r.TeamID}
}

func (r *Report) shown(scope *access.Scope) *Report {
	r.Editable = r.audience().EditableBy(scope)
	return r
}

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

func list(ctx context.Context, kind *string) ([]Report, error) {
	wanted := httpapi.Trimmed(kind)
	if wanted != "" {
		if _, _, err := readable(ctx, wanted); err != nil {
			return nil, err
		}
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	found, err := visibleReports(ctx, scope, wanted)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(report Report) bool { return !reads(registry, scope, report.RecordType) })
	for index := range found {
		found[index].shown(scope)
	}
	return found, nil
}

func reads(registry *record.Registry, scope *access.Scope, kind string) bool {
	entity := registry.Find(kind)
	return entity != nil && scope.Has(entity.Read)
}

func require(ctx context.Context, written string) (*access.Scope, *Report, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, nil, missing()
	}
	report, err := findReport(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if report == nil || !report.audience().VisibleTo(scope) {
		return nil, nil, missing()
	}
	if _, _, err := readable(ctx, report.RecordType); err != nil {
		return nil, nil, err
	}
	return scope, report.shown(scope), nil
}

func show(ctx context.Context, id string) (*Report, error) {
	_, report, err := require(ctx, id)
	return report, err
}

func editable(ctx context.Context, id string) (*access.Scope, *Report, error) {
	scope, report, err := require(ctx, id)
	if err == nil && !report.Editable {
		err = denied("only the owner or someone with settings.manage can change this report")
	}
	return scope, report, err
}

func description(written *string) *string {
	if text := httpapi.Trimmed(written); text != "" {
		return &text
	}
	return nil
}

func create(ctx context.Context, request createRequest) (*Report, error) {
	scope, entity, err := readable(ctx, request.Definition.Type)
	if err != nil {
		return nil, err
	}
	var problems fault.Problems
	report := &Report{
		ID: clock.NewID(), RecordType: entity.Type, Name: strings.TrimSpace(request.Name), Description: description(request.Description),
		OwnerID: &scope.UserID, Visualization: request.Visualization, Visibility: views.ReadVisibility(request.Visibility, &problems),
	}
	unreadable := len(problems) > 0
	report.TeamID = views.ReadTeam(request.TeamID, &problems)
	if report.Settings, err = views.ReadSettings(request.Settings, &problems); err != nil {
		return nil, err
	}
	if unreadable || problems.On("settings") {
		return nil, fields.QueryFailure(invalidReport, problems)
	}
	if report.Definition, err = defined(&request.Definition); err != nil {
		return nil, err
	}
	if err := report.check(ctx, scope, true, problems); err != nil {
		return nil, err
	}
	if err := resource.Create(ctx, report); err != nil {
		return nil, err
	}
	return report.shown(scope), nil
}

func (r *Report) check(ctx context.Context, scope *access.Scope, redefined bool, problems fault.Problems) error {
	if length := utf8.RuneCountInString(r.Name); length == 0 || length > longestName {
		problems.Check("name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	}
	if r.Description != nil && utf8.RuneCountInString(*r.Description) > longestDescription {
		problems.Check("description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	if err := r.audience().CheckTeam(ctx, "report", &problems); err != nil {
		return err
	}
	if err := fields.QueryFailure(invalidReport, problems); err != nil {
		return err
	}
	if !r.audience().SharableBy(scope) {
		return denied("missing permission to share this report with this audience")
	}
	if !redefined {
		return nil
	}
	probe := r.Definition.Aggregate
	probe.Limit, probe.Compare = new(uint32(1)), false
	_, err := query.RunAggregate(ctx, &probe)
	return within("definition", err)
}

func within(prefix string, err error) error {
	known := fault.From(err)
	if err == nil || len(known.Fields) == 0 {
		return err
	}
	moved := *known
	moved.Fields = slices.Clone(known.Fields)
	for index := range moved.Fields {
		moved.Fields[index].Field = prefix + "." + moved.Fields[index].Field
	}
	return &moved
}

func update(ctx context.Context, id string, expected *time.Time, request *updateRequest) (*Report, error) {
	scope, current, err := editable(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := resource.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	next := *current
	problems, err := next.apply(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := next.check(ctx, scope, request.Definition != nil, problems); err != nil {
		return nil, err
	}
	if len(reports.Changes(current, &next)) == 0 {
		return current, nil
	}
	if err := resource.Update(ctx, current, &next); err != nil {
		return nil, err
	}
	return next.shown(scope), nil
}

func (r *Report) apply(ctx context.Context, request *updateRequest) (problems fault.Problems, err error) {
	if request.Name != nil {
		r.Name = strings.TrimSpace(*request.Name)
	}
	if request.Description.Set {
		r.Description = description(request.Description.Value)
	}
	if request.Visibility != nil {
		if chosen := views.ReadVisibility(*request.Visibility, &problems); len(problems) == 0 {
			r.Visibility = chosen
		}
	}
	if request.TeamID.Set {
		r.TeamID = views.ReadTeam(request.TeamID.Value, &problems)
	}
	if request.Visualization != nil {
		r.Visualization = *request.Visualization
	}
	if request.Settings != nil {
		chosen, err := views.ReadSettings(*request.Settings, &problems)
		if err != nil {
			return nil, err
		}
		if chosen != nil {
			r.Settings = chosen
		}
	}
	if request.Definition == nil {
		return problems, nil
	}
	_, entity, err := readable(ctx, request.Definition.Type)
	if err != nil {
		return nil, err
	}
	r.RecordType = entity.Type
	r.Definition, err = defined(request.Definition)
	return problems, err
}

func remove(ctx context.Context, id string) error {
	_, report, err := editable(ctx, id)
	if err != nil {
		return err
	}
	return resource.Delete(ctx, report)
}

type overrides struct {
	_       payload.Strict
	Preset  *string `json:"preset"`
	From    *string `json:"from"`
	To      *string `json:"to"`
	Compare *bool   `json:"compare_to_previous"`
}

func (d *definition) overridden(by *overrides) (*query.Aggregate, error) {
	wanted := d.Aggregate
	if by.Compare != nil {
		wanted.Compare = *by.Compare
	}
	preset := httpapi.Trimmed(by.Preset)
	if preset == "" && by.From == nil && by.To == nil {
		return &wanted, nil
	}
	if d.Period == nil {
		refused := fault.Field("the report has no period field to override", "period", "the report has no period field")
		refused.Code = codePeriodRequired
		return nil, refused
	}
	if preset == "" {
		preset = string(period.Custom)
	}
	wanted.Period = &query.AggregatePeriod{Field: d.Period.Field, Preset: &preset}
	if preset == string(period.Custom) {
		wanted.Period.From, wanted.Period.To = by.From, by.To
	}
	return &wanted, nil
}

func run(ctx context.Context, id string, by *overrides) (*Report, *query.Aggregated, error) {
	_, report, err := require(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	wanted, err := report.Definition.overridden(by)
	if err != nil {
		return nil, nil, err
	}
	result, err := query.RunAggregate(ctx, wanted)
	return report, result, err
}

type download struct {
	name    string
	kind    string
	content []byte
}

func export(ctx context.Context, id, written string, by *overrides) (*download, error) {
	format := exports.Format(strings.TrimSpace(written))
	if !slices.Contains(format.Choices(), string(format)) {
		return nil, fault.Field("invalid export", "format", "must be csv or xlsx")
	}
	report, result, err := run(ctx, id, by)
	if err != nil {
		return nil, err
	}
	return report.encode(result, format)
}

func (r *Report) encode(result *query.Aggregated, format exports.Format) (*download, error) {
	content, err := gridOf(result).encode(format)
	return &download{stem(r.Name) + "." + string(format), format.MIME(), content}, err
}

func stem(name string) string {
	kept := strings.TrimSpace(strings.Map(func(letter rune) rune {
		if unicode.IsLetter(letter) || unicode.IsNumber(letter) || strings.ContainsRune("-_ ", letter) {
			return letter
		}
		return '_'
	}, name))
	if kept == "" {
		return "relatorio"
	}
	letters := []rune(kept)
	return string(letters[:min(len(letters), longestStem)])
}

type Entity struct {
	Type   string       `json:"record_type"`
	Labels field.Labels `json:"labels"`
}

func entities(ctx context.Context) ([]Entity, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	found := []Entity{}
	for _, entity := range registry.All() {
		if _, named := entity.Traits[record.PluralLabels]; named && (entity.Module == "" || state.Enabled(entity.Module)) && scope.Has(entity.Read) {
			found = append(found, Entity{entity.Type, entity.PluralLabels()})
		}
	}
	slices.SortFunc(found, func(left, right Entity) int { return strings.Compare(left.Type, right.Type) })
	return found, nil
}
