package site

import (
	"context"
	"net/http"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/organization"
)

const mostRedirects = 500

func redirectRoutes(r *httpapi.Group) {
	r.Get("/site/redirects", managed(answered(shownRedirects)))
	r.Delete("/site/redirects/{redirect_id}", managed(removal(removeRecordRedirect)))
	r.Get("/site/path-redirects", managed(answered(func(ctx context.Context) ([]pathRedirect, error) { return pathRedirects(ctx, mostRedirects) })))
	r.Post("/site/path-redirects", managed(func(w http.ResponseWriter, r *http.Request) error {
		input, err := httpapi.Body[newRedirect](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(addPathRedirect(remembering(r.Context()), &input))
	}))
	r.Delete("/site/path-redirects/{redirect_id}", managed(removal(removePathRedirect)))
	r.Post("/site/cache/purge", managed(func(w http.ResponseWriter, r *http.Request) error { return httpapi.Done(w, purgePages(r.Context())) }))
}

func removal(remove func(context.Context, int) error) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := httpapi.PathNumber(r, "redirect_id")
		if err != nil {
			return err
		}
		return httpapi.Done(w, remove(r.Context(), id))
	}
}

type shownRedirect struct {
	ID         uint64  `json:"id"`
	RecordType string  `json:"record_type"`
	Field      string  `json:"field"`
	OldValue   string  `json:"old_value"`
	NewValue   string  `json:"new_value"`
	OldPath    *string `json:"old_path"`
	NewPath    *string `json:"new_path"`
	CreatedAt  string  `json:"created_at"`
}

func (s *siteRuntime) valuePath(kind, field, value string) *string {
	for _, known := range s.routes {
		if source := &known.page.Source; source.Kind == site.Record && source.Entity == kind && source.MatchField == field {
			if path, built := known.pattern.Build(map[string]string{field: value}); built {
				return &path
			}
		}
	}
	return nil
}

func shownRedirects(ctx context.Context) ([]shownRedirect, error) {
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	found, err := recordRedirects(ctx, mostRedirects)
	shown := make([]shownRedirect, len(found))
	for index, one := range found {
		shown[index] = shownRedirect{
			ID: one.id, RecordType: one.kind, Field: one.field, OldValue: one.old, NewValue: one.to, CreatedAt: secondsText(one.createdAt),
			OldPath: runtime.valuePath(one.kind, one.field, one.old), NewPath: runtime.valuePath(one.kind, one.field, one.to),
		}
	}
	return shown, err
}

func announce(ctx context.Context, tx *database.Tx, event string, payload object, changes ...change.Field) error {
	return change.Record(ctx, tx, change.Mutation{Record: organization.Ref(), Type: event, Payload: payload, Changes: changes})
}

func removeRecordRedirect(ctx context.Context, id int) error {
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := deleteRecordRedirect(ctx, tx, id)
		if err != nil {
			return err
		}
		if found == nil {
			return fault.New(fault.NotFound, "site_redirect_not_found", "the redirect was not found")
		}
		return announce(ctx, tx, "site.redirect_deleted", object{
			"record_type": found.kind, "field": found.field, "old_value": found.old, "new_value": found.to,
		}, change.Field{Field: "site.redirect", Old: found.old + " -> " + found.to})
	})
}

type newRedirect struct {
	Source    string `json:"source_path"`
	Target    string `json:"target"`
	Permanent bool   `json:"permanent,default"`
}

func (n *newRedirect) Defaults() { n.Permanent = true }

func addPathRedirect(ctx context.Context, wanted *newRedirect) (*pathRedirect, error) {
	source, err := checkedSource(wanted.Source)
	if err != nil {
		return nil, err
	}
	target, err := checkedDestination(wanted.Target, source)
	if err != nil {
		return nil, err
	}
	runtime, err := activeRuntime(ctx)
	if err != nil {
		return nil, err
	}
	served, err := runtime.serves(ctx, source)
	if err != nil {
		return nil, err
	}
	if served {
		return nil, fault.New(fault.Conflict, "site_path_redirect_shadowed", "a page already answers at the old address; rename or unpublish it first")
	}
	made := &pathRedirect{Source: source, Target: target, Permanent: wanted.Permanent, CreatedAt: secondsText(clock.Now())}
	return made, inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		known, err := pathRedirected(ctx, tx, source)
		if err != nil {
			return err
		}
		if known {
			return fault.New(fault.Conflict, "site_path_redirect_exists", "the old address already redirects")
		}
		if made.ID, err = insertPathRedirect(ctx, tx, source, target, wanted.Permanent); err != nil {
			return err
		}
		return announce(ctx, tx, "site.path_redirect_created", object{"source_path": source, "target": target, "permanent": wanted.Permanent},
			change.Field{Field: "site.path_redirect", New: source + " -> " + target})
	})
}

func removePathRedirect(ctx context.Context, id int) error {
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		found, err := deletePathRedirect(ctx, tx, id)
		if err != nil {
			return err
		}
		if found == nil {
			return fault.New(fault.NotFound, "site_path_redirect_not_found", "the redirect was not found")
		}
		return announce(ctx, tx, "site.path_redirect_deleted", object{"source_path": found.Source, "target": found.Target},
			change.Field{Field: "site.path_redirect", Old: found.Source + " -> " + found.Target})
	})
}

func purgePages(ctx context.Context) error {
	err := inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := queueInvalidation(ctx, tx, everyTag); err != nil {
			return err
		}
		return announce(ctx, tx, "site.cache_purged", object{})
	})
	if err == nil {
		forgetPages(ctx)
	}
	return err
}
