package validation_rules

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/contracts/formulas"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
)

var guard = &record.Hooks{Priority: 30, Validating: check, Saved: countCreation}

var Module = module.Module{
	Key:        "validation_rules",
	Name:       "ValidationRules",
	Routes:     routes,
	Tables:     []string{"validation_rules", "validation_rule_creations"},
	Extensions: []any{guard, section},
	Migrations: []module.Migration{
		{Version: 1, Description: "create validation rules", File: "2550_create_validation_rules.sql"},
		{Version: 2, Description: "validation rule creation limits", File: "2551_validation_rule_creation_limits.sql"},
	},
}

type filter struct {
	RecordType *string `query:"record_type"`
}

type previewRequest struct {
	RecordType string  `json:"record_type"`
	Expression string  `json:"expression"`
	RecordID   *string `json:"record_id"`
}

type previewView struct {
	Fails   *bool             `json:"fails"`
	Formula *formulas.Preview `json:"formula"`
}

func preview(ctx context.Context, request previewRequest) (*previewView, error) {
	engine, err := formulas.ProspectiveOf(ctx)
	if err != nil {
		return nil, err
	}
	formula, matched, err := engine.Preview(ctx, formulas.PreviewRequest{RecordType: request.RecordType, Expression: request.Expression, RecordID: request.RecordID})
	return &previewView{matched, formula}, err
}

func routes(r *httpapi.Group) {
	r.Get("/validation-rules", func(w http.ResponseWriter, r *http.Request) error {
		query, err := httpapi.Query[filter](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(list(r.Context(), httpapi.Trimmed(query.RecordType)))
	})
	r.Post("/validation-rules", answering(http.StatusCreated, create))
	r.Put("/validation-rules/order", answering(http.StatusOK, reorder))
	r.Post("/validation-rules/preview", answering(http.StatusOK, preview))
	r.Get("/validation-rules/{rule_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(show(r.Context(), r.PathValue("rule_id")))
	})
	r.Patch("/validation-rules/{rule_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[UpdateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("rule_id"), expected, request))
	})
	r.Delete("/validation-rules/{rule_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("rule_id")))
	})
}

func answering[I, O any](status int, act func(context.Context, I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, status)(act(r.Context(), request))
	}
}

func managing(ctx context.Context) (*access.Scope, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	return scope, scope.Require(access.SettingsManage)
}
