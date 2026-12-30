package teaching

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/httpapi"
)

const (
	usualChanges = 50
	mostChanges  = 200
)

type changesQuery struct {
	Rule  *string `query:"rule_id"`
	Limit *uint32 `query:"limit"`
}

func Routes(r *httpapi.Group) {
	r.Get("/ai-knowledge/scopes", listing(listPlaces))
	r.Get("/ai-knowledge/rules", listing(listRules))
	r.Post("/ai-knowledge/rules", saving(http.StatusCreated, createRule))
	r.Put("/ai-knowledge/rules/{id}", saving(http.StatusOK, updateRule))
	r.Delete("/ai-knowledge/rules/{id}", doing(forgetRule))
	r.Get("/ai-knowledge/changes", answerChanges)
	r.Post("/ai-knowledge/changes/{id}/undo", doing(undoChange))
	r.Get("/ai-knowledge/records/{record_type}/{record_id}/uses", taught(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(usedOn(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	}))
	r.Get("/ai-knowledge/items", listing(listItems))
	r.Post("/ai-knowledge/propose", asking(http.StatusOK, propose))
	r.Post("/ai-knowledge/procedures", asking(http.StatusCreated, publishProcedure))
	r.Get("/ai-knowledge/attention", listing(needingAttention))
	r.Post("/ai-knowledge/disagreements", listing(disagreements))
	r.Post("/ai-knowledge/trial", asking(http.StatusOK, try))
}

func taught(answer httpapi.Handler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), teach); err != nil {
			return err
		}
		return answer(w, r)
	}
}

func listing[T any](read func(context.Context) (T, error)) httpapi.Handler {
	return taught(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(read(r.Context()))
	})
}

func doing(run func(context.Context, string) error) httpapi.Handler {
	return taught(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, run(r.Context(), r.PathValue("id")))
	})
}

func asking[I, O any](status int, run func(context.Context, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return taught(func(w http.ResponseWriter, r *http.Request) error {
			return httpapi.Respond(w, status)(run(r.Context(), input))
		})(w, r)
	}
}

func saving(status int, save func(context.Context, string, *ruleInput) (*ruleAnswer, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return asking(status, func(ctx context.Context, input ruleInput) (*ruleAnswer, error) {
			return save(ctx, r.PathValue("id"), &input)
		})(w, r)
	}
}

func answerChanges(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[changesQuery](r)
	if err != nil {
		return err
	}
	limit := usualChanges
	if wanted.Limit != nil {
		limit = int(min(max(*wanted.Limit, 1), mostChanges))
	}
	return taught(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listChanges(r.Context(), wanted.Rule, limit))
	})(w, r)
}
