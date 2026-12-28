package forms

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/people"
	"aphel/contracts/tagging"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/tenant"
)

const (
	usualPage = 25
	mostPage  = 100
	mostTags  = 100

	codeLimit = "lead_form_limit_reached"
	codeQuery = "lead_form_invalid_query"
)

func managementRoutes(r *httpapi.Group) {
	r.Get("/forms/forms", managing(answerForms))
	r.Post("/forms/forms", managed(http.StatusCreated, func(r *http.Request, input *formRequest) (any, error) { return create(r.Context(), input) }))
	r.Get("/forms/forms/{form_id}", managing(func(w http.ResponseWriter, r *http.Request) error {
		return answerForm(w)(findForm(r.Context(), r.PathValue("form_id")))
	}))
	r.Put("/forms/forms/{form_id}", managed(http.StatusOK, func(r *http.Request, input *formRequest) (any, error) {
		return replace(r.Context(), r.PathValue("form_id"), input)
	}))
	r.Delete("/forms/forms/{form_id}", managing(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("form_id")))
	}))
	r.Post("/forms/forms/{form_id}/rotate-public-id", managing(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(rotate(r.Context(), r.PathValue("form_id")))
	}))
	r.Get("/forms/forms/{form_id}/submissions", managing(answerSubmissions))
	r.Get("/forms/options", managing(func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(editorOptions(r.Context()))
	}))
	r.Post("/forms/preview", managed(http.StatusOK, func(r *http.Request, input *previewRequest) (any, error) { return preview(r.Context(), input) }))
}

func managing(next httpapi.Handler) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := access.Require(r.Context(), canManage); err != nil {
			return err
		}
		return next(w, r)
	}
}

func managed[T any](status int, act func(*http.Request, *T) (any, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[T](w, r)
		if err != nil {
			return err
		}
		return managing(func(w http.ResponseWriter, r *http.Request) error {
			return httpapi.Respond(w, status)(act(r, &input))
		})(w, r)
	}
}

func answerForm(w http.ResponseWriter) func(*countedForm, error) error {
	return func(found *countedForm, err error) error {
		if err != nil {
			return err
		}
		return httpapi.Answer(w, http.StatusOK, found.shown())
	}
}

func answerForms(w http.ResponseWriter, r *http.Request) error {
	found, err := allForms(r.Context())
	if err != nil {
		return err
	}
	shown := make([]shownForm, len(found))
	for index := range found {
		shown[index] = found[index].shown()
	}
	return httpapi.AnswerPage(w, httpapi.Page{Number: 1, Size: max(len(found), 1)}, len(found), shown)
}

func newPublicID() string { return "f_" + strings.ReplaceAll(uuid.NewString(), "-", "") }

func create(ctx context.Context, input *formRequest) (*shownForm, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	total, err := countForms(ctx)
	if err != nil {
		return nil, err
	}
	if total >= mostForms {
		return nil, fault.New(fault.Conflict, codeLimit, "the limit of 200 lead forms was reached")
	}
	accepted, err := checked(ctx, input, scope.UserID)
	if err != nil {
		return nil, err
	}
	accepted.ID, accepted.PublicID, accepted.CreatedBy = clock.NewID(), newPublicID(), scope.UserID
	return saved(ctx, eventCreated, nil, &countedForm{form: *accepted})
}

func replace(ctx context.Context, id string, input *formRequest) (*shownForm, error) {
	before, err := findForm(ctx, id)
	if err != nil {
		return nil, err
	}
	accepted, err := checked(ctx, input, before.CreatedBy)
	if err != nil {
		return nil, err
	}
	after := *before
	after.Name, after.Active, after.ActingUser, after.Definition = accepted.Name, accepted.Active, accepted.ActingUser, accepted.Definition
	return saved(ctx, eventUpdated, &before.form, &after)
}

func rotate(ctx context.Context, id string) (*shownForm, error) {
	before, err := findForm(ctx, id)
	if err != nil {
		return nil, err
	}
	after := *before
	after.PublicID = newPublicID()
	return saved(ctx, eventUpdated, &before.form, &after)
}

func saved(ctx context.Context, event string, before *form, after *countedForm) (*shownForm, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	formRows.Touch(&after.form, clock.Now(), before == nil)
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		write := formRows.Update
		if before == nil {
			write = formRows.Insert
		}
		if err := write(ctx, tx, &after.form); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Type: event, Payload: map[string]any{"form_id": after.ID, "name": after.Name, "is_active": after.Active}, Changes: formRows.Changes(before, &after.form),
		})
	})
	if err != nil {
		return nil, err
	}
	return new(after.shown()), nil
}

func remove(ctx context.Context, id string) error {
	known, err := findForm(ctx, id)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := removeForm(ctx, tx, &known.form); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Type: eventDeleted, Payload: map[string]any{"form_id": known.ID, "name": known.Name}, Changes: formRows.Changes(&known.form, nil),
		})
	})
}

func positive(r *http.Request, name string, otherwise int) (int, error) {
	written := r.URL.Query()[name]
	if len(written) == 0 {
		return otherwise, nil
	}
	number, err := strconv.ParseUint(strings.TrimPrefix(written[len(written)-1], "+"), 10, 32)
	if err != nil || number < 1 {
		return 0, fault.New(fault.Validation, codeQuery, name+" must be a positive integer")
	}
	return int(number), nil
}

func answerSubmissions(w http.ResponseWriter, r *http.Request) error {
	known, err := findForm(r.Context(), r.PathValue("form_id"))
	if err != nil {
		return err
	}
	wanted := status(r.URL.Query().Get("status"))
	if wanted != "" && wanted != accepted && wanted != spam && wanted != failed {
		return fault.New(fault.Validation, codeQuery, "status must be accepted, spam or failed")
	}
	number, err := positive(r, "page", 1)
	if err != nil {
		return err
	}
	size, err := positive(r, "per_page", usualPage)
	if err != nil {
		return err
	}
	page := httpapi.Page{Number: number, Size: min(size, mostPage)}
	found, total, err := submissionsOf(r.Context(), known.ID, wanted, page.Size, page.Offset())
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

type named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type formOptions struct {
	Contact   []target             `json:"contact_fields"`
	Pipelines []pipelineOption     `json:"workflow"`
	Tags      []tagging.TagSummary `json:"tags"`
	Users     []person             `json:"users"`
	Rules     []named              `json:"distribution_rules"`
}

func editorOptions(ctx context.Context) (*formOptions, error) {
	contact, err := targetFields(ctx)
	if err != nil {
		return nil, err
	}
	options := &formOptions{Contact: contact, Tags: []tagging.TagSummary{}, Rules: []named{}}
	if options.Pipelines, err = pipelines(ctx); err != nil {
		options.Pipelines = []pipelineOption{}
	}
	if available, err := tagging.List.Available(ctx); err != nil {
		return nil, err
	} else if available {
		found, err := tagging.List.Call(ctx, tagging.ListTags{RecordType: new(people.Record)})
		if err != nil {
			return nil, err
		}
		for _, tag := range found.Data[:min(len(found.Data), mostTags)] {
			options.Tags = append(options.Tags, tagging.TagSummary{ID: tag.ID, Name: tag.Name, Color: tag.Color})
		}
	}
	users, _ := activeUsers(ctx)
	options.Users = append([]person{}, users...)
	if selector, err := assignment.SelectorOf(ctx); err == nil && selector != nil {
		rules, _ := selector.Options(ctx, people.Record)
		for _, rule := range rules {
			options.Rules = append(options.Rules, named{rule.ID, rule.Name})
		}
	}
	return options, nil
}

func preview(ctx context.Context, input *previewRequest) (map[string]string, error) {
	known := input.definition
	known.Fields = known.Fields[:min(len(known.Fields), mostFields)]
	known.Appearance = known.Appearance.tidy()
	var problems fault.Problems
	known.Appearance.check(&problems)
	if err := coded(codeInvalid, "invalid lead form", problems); err != nil {
		return nil, err
	}
	brand, err := brandingOf(ctx)
	if err != nil {
		return nil, err
	}
	draft := &form{PublicID: textOr(input.PublicID, "preview"), Name: strings.TrimSpace(input.Name), Definition: known}
	return map[string]string{"html": draft.page(&pageState{}, &brand)}, nil
}
