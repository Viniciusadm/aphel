package reports

import (
	"context"
	"encoding/json"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/views"
	"aphel/database"
	"aphel/payload"
	"aphel/query"
	"aphel/table"
	"aphel/tenant"
)

type definition struct{ query.Aggregate }

type storedDefinition struct {
	Type     string                 `json:"record_type"`
	Filter   *query.Filter          `json:"filter,omitempty"`
	Groups   []query.GroupBy        `json:"group_by,omitempty"`
	Metrics  []query.Metric         `json:"metrics"`
	Compare  bool                   `json:"compare_to_previous"`
	Period   *query.AggregatePeriod `json:"period,omitempty"`
	Sort     []query.AggregateSort  `json:"sort,omitempty"`
	Limit    *uint32                `json:"limit,omitempty"`
	Archived query.Archived         `json:"archived"`
}

func (d definition) MarshalJSON() ([]byte, error) {
	return payload.Encode(storedDefinition{d.Type, d.Filter, d.Groups, *d.Metrics, d.Compare, d.Period, d.Sort, d.Limit, *d.Archived})
}

func (d *definition) UnmarshalJSON(content []byte) error {
	stored := storedDefinition{Metrics: []query.Metric{{Function: query.Count}}, Archived: query.WithoutArchived}
	if err := json.Unmarshal(content, &stored); err != nil {
		return err
	}
	d.Aggregate = query.Aggregate{
		Type: stored.Type, Filter: stored.Filter, Groups: append([]query.GroupBy{}, stored.Groups...), Metrics: &stored.Metrics,
		Compare: stored.Compare, Period: stored.Period, Sort: append([]query.AggregateSort{}, stored.Sort...), Limit: stored.Limit, Archived: &stored.Archived,
	}
	return nil
}

func defined(sent *query.Aggregate) (known definition, err error) {
	whole := definition{*sent}
	if whole.Metrics == nil {
		whole.Metrics = &[]query.Metric{{Function: query.Count}}
	}
	if whole.Archived == nil {
		whole.Archived = new(query.WithoutArchived)
	}
	content, err := payload.Encode(whole)
	if err != nil {
		return known, err
	}
	return known, json.Unmarshal(content, &known)
}

type definitionView struct {
	Type     string                 `json:"record_type"`
	Filter   *query.Filter          `json:"filter"`
	Groups   []query.GroupBy        `json:"group_by"`
	Metrics  []query.Metric         `json:"metrics"`
	Compare  bool                   `json:"compare_to_previous"`
	Period   *query.AggregatePeriod `json:"period"`
	Sort     []query.AggregateSort  `json:"sort"`
	Limit    *uint32                `json:"limit"`
	Archived query.Archived         `json:"archived"`
}

type Report struct {
	ID            string           `json:"id" db:"id,key"`
	RecordType    string           `json:"record_type" db:"record_type"`
	Name          string           `json:"name" db:"name,audit"`
	Description   *string          `json:"description" db:"description,audit"`
	OwnerID       *string          `json:"owner_id" db:"owner_id,fixed"`
	Visibility    views.Visibility `json:"visibility" db:"visibility,audit"`
	TeamID        *string          `json:"team_id" db:"team_id,audit"`
	Visualization Visualization    `json:"visualization" db:"visualization,audit"`
	Definition    definition       `json:"-" db:"definition,audit"`
	Settings      map[string]any   `json:"settings" db:"settings,audit"`
	Editable      bool             `json:"can_edit"`
	CreatedAt     clock.Moment     `json:"created_at" db:"created_at,fixed"`
	UpdatedAt     clock.Moment     `json:"updated_at" db:"updated_at"`
}

func (r Report) MarshalJSON() ([]byte, error) {
	type plain Report
	known := &r.Definition
	return payload.Encode(struct {
		plain
		Definition definitionView `json:"definition"`
	}{plain(r), definitionView{known.Type, known.Filter, known.Groups, *known.Metrics, known.Compare, known.Period, known.Sort, known.Limit, *known.Archived}})
}

var reports = table.New[Report]("reports")

func visibleReports(ctx context.Context, scope *access.Scope, kind string) ([]Report, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	rest := views.Restrict(database.NewStatement("WHERE ? IN ('', record_type)", kind), scope)
	return reports.Where(ctx, db, rest.Add(" ORDER BY name, id"))
}

func findReport(ctx context.Context, id string) (*Report, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return reports.Find(ctx, db, id)
}
