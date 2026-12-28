package filling

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/httpapi"
	"aphel/payload"
	"aphel/records"
)

const (
	review access.Permission = "ai_fields.review"
	manage access.Permission = "ai_fields.manage"

	usualSuggestions = 50
	mostSuggestions  = 200
)

type fillRequest struct {
	_     payload.Strict
	Type  string   `json:"record_type"`
	ID    string   `json:"record_id"`
	Text  *string  `json:"text"`
	Files []string `json:"file_ids,default"`
}

type queued struct {
	Queued bool `json:"queued"`
}

func Routes(r *httpapi.Group) {
	r.Get("/ai-fields/rules", listing(manage, rulesShown))
	r.Get("/ai-fields/rules/choices", listing(manage, choices))
	r.Put("/ai-fields/rules", answerSavedRule)
	r.Delete("/ai-fields/rules", answerReset)
	r.Get("/ai-fields/suggestions", answerSuggestions)
	r.Get("/ai-fields/records/{record_type}/{record_id}/decisions", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(latest(r.Context(), r.PathValue("record_type"), r.PathValue("record_id")))
	})
	r.Post("/ai-fields/decisions/{id}/accept", handling(accept))
	r.Post("/ai-fields/decisions/{id}/dismiss", handling(dismiss))
	r.Post("/ai-fields/fill", answerFill)
	r.Get("/ai-fields/examples", answerExamples)
	r.Patch("/ai-fields/examples/{id}", answerEdited)
	r.Post("/ai-fields/examples/{id}/approve", reviewing(true))
	r.Post("/ai-fields/examples/{id}/reject", reviewing(false))
}

func listing[T any](permission access.Permission, read func(context.Context) (T, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), permission); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(read(r.Context()))
	}
}

func handling(run func(context.Context, string) (*decision, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(run(r.Context(), r.PathValue("id")))
	}
}

func answerSavedRule(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[ruleInput](w, r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), manage); err != nil {
		return err
	}
	if err := saveRule(r.Context(), &input); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(rulesShown(r.Context()))
}

func answerReset(w http.ResponseWriter, r *http.Request) error {
	key, err := httpapi.Query[struct {
		Type  string `query:"record_type"`
		Field string `query:"field_key"`
	}](r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), manage); err != nil {
		return err
	}
	return httpapi.Done(w, resetRule(r.Context(), key.Type, key.Field))
}

func answerSuggestions(w http.ResponseWriter, r *http.Request) error {
	asked, err := httpapi.Query[struct {
		Type  *string `query:"record_type"`
		Limit *uint64 `query:"limit"`
	}](r)
	if err != nil {
		return err
	}
	limit := usualSuggestions
	if asked.Limit != nil {
		limit = int(min(max(*asked.Limit, 1), mostSuggestions))
	}
	return httpapi.Respond(w, http.StatusOK)(suggestions(r.Context(), value(asked.Type), limit))
}

func answerFill(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[fillRequest](w, r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	wanted, err := input.command(ctx, byHand)
	if err != nil {
		return err
	}
	wanted.Overwrite = false
	if err := fill(actingAsAI(ctx), wanted); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(latest(ctx, input.Type, input.ID))
}

func (r *fillRequest) command(ctx context.Context, trigger string) (*command, error) {
	subject, err := records.Accessible(ctx, r.Type, r.ID, records.Updating)
	if err != nil {
		return nil, err
	}
	ids, err := fileIDs(r.Files)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	wanted := &command{Type: r.Type, RecordID: subject.ID, Trigger: trigger, Overwrite: !isPerson(scope), Text: r.Text, Files: ids}
	if isPerson(scope) || trigger == byHand {
		wanted.RequestedBy = &scope.UserID
	}
	return wanted, nil
}

func answerExamples(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), review); err != nil {
		return err
	}
	asked := r.URL.Query()
	status := Pending
	if asked.Has("status") {
		status = asked.Get("status")
	}
	if status != Pending && status != Approved && status != Rejected {
		return refused(codeExample, "invalid example filter", "status", "use pending, approved or rejected")
	}
	found, total, err := listExamples(r.Context(), status, page.Offset(), page.Size)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func answerEdited(w http.ResponseWriter, r *http.Request) error {
	input, err := httpapi.Body[exampleInput](w, r)
	if err != nil {
		return err
	}
	if err := access.Require(r.Context(), review); err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(editExample(r.Context(), r.PathValue("id"), &input))
}

func reviewing(approve bool) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[struct {
			_       payload.Strict
			Version uint32 `json:"version"`
		}](w, r)
		if err != nil {
			return err
		}
		if err := access.Require(r.Context(), review); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(reviewExample(r.Context(), r.PathValue("id"), input.Version, approve))
	}
}
