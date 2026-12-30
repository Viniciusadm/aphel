package deals

import (
	"cmp"
	"net/http"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/native"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const invalidBoard = "invalid board query"

type boardQuery struct {
	PipelineID *string `query:"pipeline_id"`
	StageID    *string `query:"stage_id"`
	PerColumn  *int    `query:"per_column"`
	Page       *int    `query:"page"`
}

type column struct {
	Stage   workflow.PipelineStage `json:"stage"`
	Count   int                    `json:"count"`
	Total   *string                `json:"total_amount,omitempty"`
	HasMore bool                   `json:"has_more"`
	Items   []record.Values        `json:"items"`
}

type board struct {
	Pipeline  any      `json:"pipeline"`
	Page      int      `json:"page"`
	PerColumn int      `json:"per_column"`
	Columns   []column `json:"columns"`
}

func openBoard(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.CheckedQuery[boardQuery](r)
	if err != nil {
		return err
	}
	wanted.Page, wanted.PerColumn = cmp.Or(wanted.Page, new(1)), cmp.Or(wanted.PerColumn, new(20))
	var problems fault.Problems
	if *wanted.PerColumn < 1 || *wanted.PerColumn > 100 {
		problems.Check("per_column", "must be an integer between 1 and 100")
	}
	if *wanted.Page < 1 {
		problems.Check("page", "must be at least 1")
	}
	if err := problems.Failure(invalidBoard); err != nil {
		return err
	}
	filter, _, err := query.FromRequest(r)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(wanted.build(r, filter))
}

func (q *boardQuery) build(r *http.Request, filter *query.Query) (*board, error) {
	ctx := r.Context()
	if err := access.Require(ctx, entity.Read); err != nil {
		return nil, err
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	pipeline, stages, err := q.stages(r)
	if err != nil {
		return nil, err
	}
	within := func(conditions ...query.Filter) *query.Filter {
		if filter.Filter != nil {
			conditions = append([]query.Filter{*filter.Filter}, conditions...)
		}
		return query.And(conditions...)
	}
	inPipeline := *query.Where(pipelineField, "eq", pipeline.ID)
	plan, err := query.Prepare(ctx, owner, &query.Query{Filter: within(inPipeline), Search: filter.Search, Archived: filter.Archived, Limit: 1})
	if err != nil {
		return nil, err
	}
	if err := plan.Constrain(ctx); err != nil {
		return nil, err
	}
	totals, err := stageTotals(ctx, plan)
	if err != nil {
		return nil, err
	}
	redaction, err := fields.RedactionFor(ctx, owner)
	if err != nil {
		return nil, err
	}
	built := &board{Pipeline: pipelineSummary(pipeline), Page: *q.Page, PerColumn: *q.PerColumn, Columns: make([]column, len(stages))}
	var ids []string
	listed := make([][]string, len(stages))
	for index, stage := range stages {
		found, count, err := query.List(ctx, owner, &query.Query{
			Filter: within(inPipeline, *query.Where(stageField, "eq", stage.ID)), Sort: filter.Sort, Search: filter.Search, Archived: filter.Archived,
			Offset: (*q.Page - 1) * *q.PerColumn, Limit: *q.PerColumn,
		})
		if err != nil {
			return nil, err
		}
		listed[index], ids = found, append(ids, found...)
		built.Columns[index] = column{Stage: stage, Count: count, HasMore: count > *q.Page**q.PerColumn, Items: []record.Values{}}
		if !redaction.Hides(amountField) {
			total := totals[stage.ID].amount.StringFixed(2)
			built.Columns[index].Total = &total
		}
	}
	return built, built.fill(r, owner, ids, listed)
}

func (b *board) fill(r *http.Request, owner *record.Entity, ids []string, listed [][]string) error {
	items, err := records.Routed(r.Context(), owner, ids)
	if err != nil {
		return err
	}
	byID := make(map[string]record.Values, len(items))
	for _, item := range items {
		byID[item["id"].(string)] = item
	}
	for index, found := range listed {
		for _, id := range found {
			if byID[id] != nil {
				b.Columns[index].Items = append(b.Columns[index].Items, byID[id])
			}
		}
	}
	return nil
}

func (q *boardQuery) stages(r *http.Request) (*workflow.Pipeline, []workflow.PipelineStage, error) {
	ctx := r.Context()
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, err
	}
	var pipeline *workflow.Pipeline
	if httpapi.Trimmed(q.PipelineID) != "" {
		pipeline, err = (&asking{&details{}, catalog, scope, nil}).visiblePipeline(ctx, *q.PipelineID)
	} else {
		pipeline, err = usualPipeline(ctx, catalog, scope)
	}
	if err != nil {
		return nil, nil, err
	}
	if pipeline == nil {
		return nil, nil, workflow.PipelineMissing()
	}
	every, err := catalog.Stages(ctx, pipeline.ID)
	if err != nil {
		return nil, nil, err
	}
	wanted := ""
	if q.StageID != nil {
		wanted, _ = clock.ParseID(*q.StageID)
	}
	var stages []workflow.PipelineStage
	for _, stage := range every {
		if stage.Active && (q.StageID == nil || stage.ID == wanted) {
			stages = append(stages, stage)
		}
	}
	if q.StageID != nil && len(stages) == 0 {
		return nil, nil, fault.Field(invalidBoard, stageField, "must be an active stage of the pipeline")
	}
	return pipeline, stages, nil
}

func pipelineSummary(pipeline *workflow.Pipeline) any {
	return map[string]any{"id": pipeline.ID, "record_type": pipeline.RecordType, "name": pipeline.Name, "is_default": pipeline.IsDefault, "is_active": pipeline.Active}
}
