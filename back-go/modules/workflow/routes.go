package workflow

import (
	"context"
	"net/http"
	"time"

	contract "aphel/contracts/workflow"
	"aphel/httpapi"
)

type pipelineQuery struct {
	RecordType string `query:"record_type"`
}

type stageQuery struct {
	PipelineID *string `query:"pipeline_id"`
	Inactive   *bool   `query:"include_inactive"`
	Search     *string `query:"search"`
}

type reasonQuery struct {
	Inactive *bool   `query:"include_inactive"`
	Search   *string `query:"search"`
}

func routes(r *httpapi.Group) {
	pipelineRoutes(r)
	stageRoutes(r)
	reasonRoutes(r)
	r.Get("/pipeline-stages/{stage_id}/guidance", acting("stage_id", showGuidance))
	r.Put("/pipeline-stages/{stage_id}/guidance", versioned("stage_id", updateGuidance))
	r.Get("/workflow/records/{record_type}/{record_id}/checklist", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(showChecklist(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Put("/workflow/records/{record_type}/{record_id}/checklist/{item_id}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[CheckRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(checkItem(r.Context(), r.PathValue("record_type"), r.PathValue("record_id"), r.PathValue("item_id"), request.Done))
	})
}

func pipelineRoutes(r *httpapi.Group) {
	r.Get("/workflow", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[pipelineQuery](r)
		if err != nil {
			return err
		}
		return paged(w, r, func(ctx context.Context) ([]contract.PipelineView, error) {
			return listPipelines(ctx, query.RecordType)
		})
	})
	r.Post("/workflow", creating(createPipeline))
	r.Put("/workflow/order", ordered(reorderPipelines))
	r.Get("/workflow/required-fields", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(requirableFields(r.Context()))
	})
	r.Get("/workflow/{pipeline_id}", acting("pipeline_id", showPipeline))
	r.Patch("/workflow/{pipeline_id}", versioned("pipeline_id", updatePipeline))
	r.Delete("/workflow/{pipeline_id}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[RemovePipelineRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, deletePipeline(r.Context(), r.PathValue("pipeline_id"), request))
	})
	r.Post("/workflow/{pipeline_id}/default", acting("pipeline_id", setDefaultPipeline))
	for verb, active := range map[string]bool{"activate": true, "deactivate": false} {
		r.Post("/workflow/{pipeline_id}/"+verb, acting("pipeline_id", func(ctx context.Context, id string) (*contract.PipelineView, error) {
			return setPipelineActive(ctx, id, active)
		}))
	}
	r.Post("/workflow/{pipeline_id}/stages", within("pipeline_id", http.StatusCreated, createStage))
	r.Put("/workflow/{pipeline_id}/stages/order", within("pipeline_id", http.StatusOK, reorderStages))
}

func stageRoutes(r *httpapi.Group) {
	r.Get("/pipeline-stages", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.CheckedQuery[stageQuery](r)
		if err != nil {
			return err
		}
		return paged(w, r, func(ctx context.Context) ([]contract.PipelineStage, error) {
			return listStages(ctx, query.PipelineID, isTrue(query.Inactive), query.Search)
		})
	})
	r.Get("/pipeline-stages/{stage_id}", acting("stage_id", showStage))
	r.Patch("/pipeline-stages/{stage_id}", versioned("stage_id", updateStage))
	r.Post("/pipeline-stages/{stage_id}/activate", acting("stage_id", activateStage))
	r.Post("/pipeline-stages/{stage_id}/deactivate", within("stage_id", http.StatusOK, deactivateStage))
	r.Delete("/pipeline-stages/{stage_id}", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.CheckedQuery[RemoveStageRequest](r)
		if err != nil {
			return err
		}
		return httpapi.Done(w, deleteStage(r.Context(), r.PathValue("stage_id"), request))
	})
}

func reasonRoutes(r *httpapi.Group) {
	r.Get("/lost-reasons", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.CheckedQuery[reasonQuery](r)
		if err != nil {
			return err
		}
		return paged(w, r, func(ctx context.Context) ([]contract.Reason, error) {
			return listReasons(ctx, isTrue(query.Inactive), query.Search)
		})
	})
	r.Post("/lost-reasons", creating(createReason))
	r.Put("/lost-reasons/order", ordered(reorderReasons))
	r.Get("/lost-reasons/{reason_id}", acting("reason_id", showReason))
	r.Patch("/lost-reasons/{reason_id}", versioned("reason_id", updateReason))
}

func isTrue(flag *bool) bool { return flag != nil && *flag }

func paged[T any](w http.ResponseWriter, r *http.Request, list func(context.Context) ([]T, error)) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	rows, err := list(r.Context())
	if err != nil {
		return err
	}
	return httpapi.Paginate(w, page, rows)
}

func acting[T any](name string, act func(context.Context, string) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(act(r.Context(), r.PathValue(name)))
	}
}

func creating[I, O any](create func(context.Context, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	}
}

func ordered[O any](reorder func(context.Context, OrderRequest) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[OrderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(reorder(r.Context(), request))
	}
}

func within[I, O any](name string, status int, act func(context.Context, string, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, status)(act(r.Context(), r.PathValue(name), request))
	}
}

func versioned[I, O any](name string, update func(context.Context, string, *time.Time, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue(name), expected, request))
	}
}
