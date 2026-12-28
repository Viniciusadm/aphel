package exports

import (
	"context"
	"net/http"

	"aphel/change"
	"aphel/contracts/exports"
	"aphel/contracts/notifications"
	"aphel/files"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/payload"
)

var Module = module.Module{
	Key:         exports.Key,
	Name:        "Exports",
	Description: "CSV and XLSX exports of filtered records, the generated file helpers and the worker state shared by the data modules",
	Routes:      routes,
	Tables:      []string{"export_jobs"},
	Contracts:   []module.Contract{exports.Contract},
	Jobs:        map[string]jobs.Handler{runKind: Run},
	Extensions: []any{
		exports.Requester(requester{}),
		files.Reference{Table: "export_jobs", Column: "file_id", Generated: files.ForRequester},
		notifications.Definition{Kind: exports.ReadyNotification, Channels: notifications.Channels},
		notifications.Definition{Kind: exports.FailedNotification, Channels: notifications.Channels},
		source, headlines, requestOperation,
	},
	Migrations: []module.Migration{{Version: 1, Description: "create export jobs", File: "0001_create_export_jobs.sql"}},
}

var requestOperation = module.Handle(module.Operation[request, *exports.Job]{Key: "exports.request"}, module.Spec{
	Description: "Queue a CSV or XLSX export of records the actor can read (at most 100 000); the requester is notified when the file is ready: { record_type, format: csv|xlsx, filter?, sort?, search?, archived?: exclude|include|only, columns? } -> { id, record_type, format, status, columns, file_id, row_count, failure_reason, requested_by, created_at, .. }",
	Effect:      module.Writes, Durable: true,
}, asked)

func asked(ctx context.Context, sent request) (*exports.Job, error) {
	wanted, err := sent.wanted()
	if err != nil {
		return nil, err
	}
	return start(ctx, wanted)
}

var source = &notifications.Source{
	Key:     exports.Key,
	Accepts: func(event string) bool { return event == eventCompleted || event == eventFailed },
	Intents: func(ctx context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		sent := map[string]any{}
		if err := payload.Decode(event.Payload, &sent); err != nil {
			return nil, err
		}
		data := map[string]any{"export_id": sent["export_id"], "record_type": sent["record_type"], "format": sent["format"]}
		if event.Type == eventFailed {
			return notifications.JobIntents(ctx, event, exports.FailedNotification, "", data)
		}
		link := ""
		if file, given := sent["file_id"].(string); given {
			link = "/api/v1/files/" + file
		}
		data["file_id"], data["row_count"] = sent["file_id"], sent["row_count"]
		return notifications.JobIntents(ctx, event, exports.ReadyNotification, link, data)
	},
}

var headlines = &notifications.Texts{
	Headline: func(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
		if view.Data["export_id"] == nil {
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
		return locale.Pick("Baixar arquivo", "Download file"), view.Data["export_id"] != nil && view.Kind == exports.ReadyNotification
	},
}

func routes(r *httpapi.Group) {
	r.Post("/exports", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[request](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusAccepted)(asked(r.Context(), sent))
	})
	r.Get("/exports", func(w http.ResponseWriter, r *http.Request) error {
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
	r.Get("/exports/{export_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("export_id")))
	})
	r.Delete("/exports/{export_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("export_id")))
	})
}
