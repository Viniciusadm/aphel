package entities

import (
	"context"
	"net/http"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/fault"
	"aphel/fields"
	"aphel/httpapi"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
)

const (
	mostRequested  = 200
	mostOptions    = 50
	defaultOptions = 20

	codeOptionsInvalid = "reference_options_invalid"
	codeFieldNotFound  = "reference_field_not_found"
)

type Option struct {
	ID    string  `json:"id"`
	Title *string `json:"title"`
	Code  *string `json:"code"`
}

type optionsQuery struct {
	Search *string `query:"search"`
	IDs    *string `query:"ids"`
	Limit  *uint64 `query:"limit"`
}

func invalidOptions(problem string) error {
	failure := fault.Field("invalid reference options request", "ids", problem)
	failure.Code = codeOptionsInvalid
	return failure
}

func (q optionsQuery) identities() ([]string, error) {
	var ids []string
	for written := range strings.SplitSeq(httpapi.Trimmed(q.IDs), ",") {
		if written = strings.TrimSpace(written); written == "" {
			continue
		}
		id, ok := clock.ParseID(written)
		if !ok {
			return nil, invalidOptions("must be record identities")
		}
		ids = append(ids, id)
	}
	if len(ids) > mostRequested {
		return nil, invalidOptions("at most 200 identities may be requested")
	}
	return ids, nil
}

func answerOptions(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[optionsQuery](r)
	if err != nil {
		return err
	}
	ids, err := wanted.identities()
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(optionsOf(r.Context(), r.PathValue("entity"), r.PathValue("field"), wanted, ids))
}

func optionsOf(ctx context.Context, kind, key string, wanted optionsQuery, ids []string) ([]Option, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	source, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, source)
	if err != nil {
		return nil, err
	}
	known := set.Active(key)
	if known == nil || known.Config.Target == "" {
		return nil, fault.New(fault.NotFound, codeFieldNotFound, "reference field not found")
	}
	if err := mayName(ctx, app, source, known, len(ids) == 0); err != nil {
		return nil, err
	}
	ctx = access.With(ctx, access.System())
	if len(ids) == 0 {
		target, err := registry.Require(known.Config.Target)
		if err != nil {
			return nil, err
		}
		if ids, err = choices(ctx, target, wanted); err != nil {
			return nil, err
		}
	}
	labels, err := records.Labels(ctx, known.Config.Target, ids)
	if err != nil {
		return nil, err
	}
	options := []Option{}
	for _, id := range ids {
		if label, found := labels[id]; found {
			options = append(options, Option{id, label.Title, label.Code})
			delete(labels, id)
		}
	}
	return options, nil
}

func mayName(ctx context.Context, app *module.App, source *record.Entity, known *fields.Resolved, choosing bool) error {
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	allowed := scope.Has(source.Read)
	if choosing {
		allowed = false
		for _, name := range []string{"update", "create"} {
			permission := action(app, source, name)
			allowed = allowed || permission != nil && scope.Has(*permission)
		}
		allowed = allowed && known.Access == fields.Editable
	}
	if !allowed {
		return fault.New(fault.Forbidden, access.CodePermissionDenied, "you are not allowed to change this record")
	}
	return nil
}

func choices(ctx context.Context, target *record.Entity, wanted optionsQuery) ([]string, error) {
	limit := uint64(defaultOptions)
	if wanted.Limit != nil {
		limit = min(max(*wanted.Limit, 1), mostOptions)
	}
	ids, _, err := query.List(ctx, target, &query.Query{Search: httpapi.Trimmed(wanted.Search), Limit: int(limit)})
	return ids, err
}
