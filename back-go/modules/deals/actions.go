package deals

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/native"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"
)

var embedded = []string{"stage", "contact", "company", "owner", "lost_reason"}

func routes(r *httpapi.Group) {
	r.Get("/deals/board", openBoard)
	native.Routes[request](r, native.Collection{Path: "/deals", Param: "deal_id", Kind: kind, Missing: missing, Plain: true, Embedded: embedded})
	r.Post("/deals/{deal_id}/archive", httpapi.Finding("deal_id", archiving(true)))
	r.Post("/deals/{deal_id}/unarchive", httpapi.Finding("deal_id", archiving(false)))
	r.Post("/deals/{deal_id}/move", httpapi.Changing(http.StatusOK, "deal_id", moveToStage))
	r.Post("/deals/{deal_id}/move-pipeline", httpapi.Changing(http.StatusOK, "deal_id", moveToPipeline))
	r.Post("/deals/{deal_id}/lost", httpapi.Changing(http.StatusOK, "deal_id", lose))
	r.Post("/deals/{deal_id}/reopen", httpapi.Changing(http.StatusOK, "deal_id", reopen))
	r.Post("/deals/{deal_id}/won", httpapi.Finding("deal_id", win))
	teamRoutes(r)
	reportRoutes(r)
}

func visible(ctx context.Context, id string) (record.Values, error) {
	found, err := native.Visible(ctx, kind, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

type move struct {
	values record.Values
	note   *string
	fields record.Values
}

func (m *move) input(owner *record.Entity) *records.Input {
	values, custom := record.Values{}, record.Values{}
	for key, value := range m.fields {
		if place := fieldAmong(key); place {
			values[key] = fieldValue(key, value)
			continue
		}
		custom[key] = value
	}
	for key, value := range m.values {
		values[key] = value
	}
	input := detailed(owner, &records.Input{Values: values, Custom: custom}, payload.Optional[string]{Set: m.note != nil, Value: m.note})
	input.Extra.(*details).transition = len(m.fields) == 0
	return input
}

func fieldAmong(key string) bool {
	for _, known := range movable {
		if known == key {
			return true
		}
	}
	return false
}

func act(ctx context.Context, id string, moving *move) (record.Values, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	return changed(ctx, owner, id, records.Update(ctx, owner, id, moving.input(owner)))
}

func changed(ctx context.Context, owner *record.Entity, id string, err error) (record.Values, error) {
	if err != nil {
		return nil, err
	}
	known, _ := clock.ParseID(id)
	items, err := records.Routed(ctx, owner, []string{known})
	if err == nil && len(items) == 0 {
		err = missing()
	}
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

func chosen(values record.Values, reason *string) record.Values {
	if reason != nil {
		values[reasonField] = *reason
	}
	return values
}

func moveToStage(ctx context.Context, id string, request moveRequest) (record.Values, error) {
	return act(ctx, id, &move{chosen(record.Values{stageField: request.StageID}, request.Reason), request.Note, request.Fields})
}

func moveToPipeline(ctx context.Context, id string, request movePipelineRequest) (record.Values, error) {
	pipeline, stage, err := destination(ctx, id, &request)
	if err != nil {
		return nil, err
	}
	return act(ctx, id, &move{chosen(record.Values{pipelineField: pipeline, stageField: stage}, request.Reason), request.Note, request.Fields})
}

func destination(ctx context.Context, id string, request *movePipelineRequest) (pipeline, stage string, err error) {
	current, err := placeOf(ctx, id)
	if err != nil {
		return "", "", err
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return "", "", err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return "", "", err
	}
	a := &asking{&details{}, catalog, scope, current}
	wanted, err := a.visiblePipeline(ctx, request.PipelineID)
	if err != nil {
		return "", "", err
	}
	if wanted == nil {
		return "", "", fault.Field(invalid, pipelineField, pipelineUnknown)
	}
	if stage = httpapi.Trimmed(request.StageID); stage != "" {
		return wanted.ID, stage, nil
	}
	from, err := a.origin(ctx, catalog, current)
	if err != nil {
		return "", "", err
	}
	stages, err := catalog.Stages(ctx, wanted.ID)
	if err != nil {
		return "", "", err
	}
	first := workflow.FirstActive(stages, from.Kind)
	if first == nil {
		return "", "", fault.Field(invalid, stageField, noStageOfKind)
	}
	return wanted.ID, first.ID, nil
}

func changeable(ctx context.Context, written string) (string, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	if err := access.Require(ctx, owner.Update); err != nil {
		return "", err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return "", missing()
	}
	allowed, err := query.Allows(ctx, owner, owner.Update, id)
	if err == nil && !allowed {
		err = missing()
	}
	return id, err
}

func placeOf(ctx context.Context, written string) (record.Values, error) {
	id, err := changeable(ctx, written)
	if err != nil {
		return nil, err
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	found, err := records.Columns(ctx, owner, []string{id}, pipelineField, stageField, statusField)
	return found[id], err
}

func archiving(archived bool) func(context.Context, string) (record.Values, error) {
	return func(ctx context.Context, id string) (record.Values, error) {
		owner, err := native.EntityOf(ctx, kind)
		if err != nil {
			return nil, err
		}
		return changed(ctx, owner, id, records.SetArchived(ctx, owner, id, archived))
	}
}

func win(ctx context.Context, id string) (record.Values, error) {
	return act(ctx, id, &move{values: record.Values{statusField: won}})
}

func lose(ctx context.Context, id string, request loseRequest) (record.Values, error) {
	return act(ctx, id, &move{values: record.Values{statusField: lost, reasonField: optional(request.Reason)}, note: request.Note})
}

func reopen(ctx context.Context, id string, request reopenRequest) (record.Values, error) {
	values := record.Values{statusField: open}
	if request.StageID != nil {
		values[stageField] = *request.StageID
	}
	return act(ctx, id, &move{values: values})
}

func inTransaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}
