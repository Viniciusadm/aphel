package org_export

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/exports"
	"aphel/contracts/notifications"
	"aphel/contracts/search"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/installer"
	"aphel/jobs"
	"aphel/limit"
	"aphel/mail"
	"aphel/module"
	"aphel/payload"
	"aphel/tenant"
)

const (
	largestUpload = 2 << 30
	tooMany       = "too many restore attempts; wait a little and try again"
)

var (
	perAddress = limit.Limiter{Scope: "installer.restore_address", Limit: 5, Window: time.Hour}
	overall    = limit.Limiter{Scope: "installer.restore", Limit: 20, Window: time.Hour}
)

var Module = module.Module{
	Key:         "org_export",
	Name:        "Full export",
	Description: "Full export of the organization (zip with records, relationships, files, configuration and manifest) and its restoration",
	Routes:      routes,
	Tables:      []string{"organization_exports"},
	Permissions: []access.Definition{{Permission: permission, Roles: []string{access.AdminRole}}},
	Jobs:        map[string]jobs.Handler{runKind: run},
	Extensions: []any{
		files.Reference{Table: "organization_exports", Column: "file_id", Generated: files.Restricted},
		source, headlines, exporter{}, exportCommand, importCommand,
	},
	Migrations: []module.Migration{{Version: 1, Description: "create organization exports", File: "0001_create_organization_exports.sql"}},
}

var source = &notifications.Source{
	Key:     "org_export",
	Accepts: func(event string) bool { return event == eventCompleted || event == eventFailed },
	Intents: func(ctx context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		var sent runJob
		if err := payload.Decode(event.Payload, &sent); err != nil {
			return nil, err
		}
		kind := exports.ReadyNotification
		if event.Type == eventFailed {
			kind = exports.FailedNotification
		}
		return notifications.JobIntents(ctx, event, kind, "/data/org-export", map[string]any{"organization_export_id": sent.ExportID})
	},
}

var headlines = &notifications.Texts{
	Headline: func(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
		if view.Data["organization_export_id"] == nil {
			return "", false
		}
		switch view.Kind {
		case exports.ReadyNotification:
			return locale.Pick("Sua exportação está pronta", "Your export is ready"), true
		case exports.FailedNotification:
			return locale.Pick("Sua exportação falhou", "Your export failed"), true
		}
		return "", false
	},
	ActionLabel: func(view *notifications.View, locale mail.Locale) (string, bool) {
		known := view.Kind == exports.ReadyNotification || view.Kind == exports.FailedNotification
		return locale.Pick("Ver exportações", "View exports"), known && view.Data["organization_export_id"] != nil
	},
}

func routes(r *httpapi.Group) {
	r.Post("/organization-exports", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[request](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusAccepted)(start(r.Context(), sent))
	})
	r.Get("/organization-exports", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Get("/organization-exports/{export_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("export_id")))
	})
	r.Get("/organization-exports/{export_id}/download", func(w http.ResponseWriter, r *http.Request) error {
		file, err := prepared(r.Context(), r.PathValue("export_id"))
		if err != nil {
			return err
		}
		return file.Serve(w, r)
	})
	r.Delete("/organization-exports/{export_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("export_id")))
	})
	r.Open(http.MethodPost, "/installer/restore", restoreUpload)
}

func restoreUpload(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	if err := installer.Available(ctx); err != nil {
		return err
	}
	address := "unknown"
	if known := identity.ClientOf(ctx).IP; known != nil {
		address = *known
	}
	if err := perAddress.Check(ctx, address, tooMany); err != nil {
		return err
	}
	if err := overall.Check(ctx, "installer", tooMany); err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, largestUpload)
	location, discard, err := received(r)
	if err != nil {
		return err
	}
	defer discard()
	done, err := restore(ctx, location)
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "installation restored from a backup", "export_id", done.ExportID)
	reindex(ctx)
	return httpapi.Respond(w, http.StatusCreated)(map[string]any{"restored": true}, nil)
}

func received(r *http.Request) (location string, discard func(), err error) {
	parts, err := files.FormParts(r)
	if err != nil {
		return "", nil, err
	}
	location, discard, err = temporary("aphel-installer-restore-*.zip")
	if err != nil {
		return "", nil, err
	}
	taken := false
	for {
		part, err := parts.NextPart()
		if err == io.EOF && taken {
			return location, discard, nil
		}
		switch {
		case err == io.EOF:
			err = fault.New(fault.Validation, "", "the form must include a file")
		case err != nil:
			err = files.InvalidPart(err)
		case part.FormName() != "file" || taken:
			err = fault.New(fault.Validation, "", "unexpected or repeated form field")
		default:
			taken = true
			if _, _, err = keep(part, location); err != nil {
				err = files.InvalidPart(err)
			}
		}
		if err != nil {
			discard()
			return "", nil, err
		}
	}
}

func reindex(ctx context.Context) {
	maintenance, enabled, err := module.Provider[search.Maintenance](ctx)
	if err == nil && enabled {
		var db *database.DB
		if db, err = tenant.DB(ctx); err == nil {
			err = db.Transaction(ctx, func(tx *database.Tx) error {
				_, err := jobs.Enqueue(ctx, tx, maintenance.Job())
				return err
			})
		}
	}
	if err != nil {
		slog.WarnContext(ctx, "failed to queue the search reindex after a restore", "error", err)
	}
}
