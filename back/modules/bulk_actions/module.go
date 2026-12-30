package bulk_actions

import (
	"context"
	"net/http"

	"aphel/change"
	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/outbox"
	"aphel/payload"
)

const (
	finishedNotice = "bulk_operation_finished"
	failedNotice   = "bulk_operation_failed"
	operationsPath = "/data/bulk-operations"
)

type listQuery struct {
	Status *string `query:"status"`
}

type itemsQuery struct {
	Outcome *string `query:"outcome"`
}

var Module = module.Module{
	Key:         "bulk_actions",
	Name:        "Bulk actions",
	Description: "Bulk actions over selected records or every record of a filter, with progress and report",
	After:       []string{"exports"},
	Routes:      routes,
	Tables:      []string{"bulk_operation_items", "bulk_operations"},
	Jobs:        map[string]jobs.Handler{runKind: run},
	Consumers: []outbox.Consumer{{
		Name:    "bulk_actions.notifications",
		When:    func(_ context.Context, event string) bool { return event == eventCompleted || event == eventFailed },
		Consume: notify,
	}},
	Extensions: []any{
		notifications.Definition{Kind: finishedNotice, Channels: notifications.Channels},
		notifications.Definition{Kind: failedNotice, Channels: notifications.Channels},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create bulk operations", File: "0001_create_bulk_operations.sql"}},
}

func notify(ctx context.Context, event change.Event) error {
	sent := map[string]any{}
	if err := payload.Decode(event.Payload, &sent); err != nil {
		return err
	}
	requester, _ := sent["requested_by"].(string)
	if requester == "" || event.Type == eventCompleted && sent["background"] != true {
		return nil
	}
	recordType, _ := sent["record_type"].(string)
	label, err := notifications.RecordTypeLabel(ctx, recordType, mail.Portuguese)
	if err != nil {
		return err
	}
	kind, title, link := finishedNotice, "Ação em massa concluída: "+label, operationsPath
	if event.Type == eventFailed {
		kind, title = failedNotice, "Ação em massa falhou: "+label
	}
	if id, given := sent["operation_id"].(string); given {
		link += "?operation=" + id
	}
	data := map[string]any{"title": title, "record_type": recordType}
	for _, key := range []string{"operation_id", "action", "total", "succeeded", "skipped", "failed"} {
		data[key] = sent[key]
	}
	_, err = notifications.Dispatch(ctx, notifications.Intent{
		Recipient: requester, Kind: kind, Title: title, DedupeKey: notifications.EventKey(&event, kind), Link: &link, Data: data,
	})
	return err
}

func routes(r *httpapi.Group) {
	r.Post("/bulk-operations", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[startRequest](w, r)
		if err != nil {
			return err
		}
		started, err := start(r.Context(), sent)
		if err != nil {
			return err
		}
		answered := http.StatusOK
		if started.Status == queued {
			answered = http.StatusAccepted
		}
		return httpapi.Respond(w, answered)(started.shown(), nil)
	})
	r.Get("/bulk-operations", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.CheckedQuery[listQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted := status(httpapi.Trimmed(sent.Status))
		switch wanted {
		case "", queued, running, completed, failed:
		default:
			return fault.Field("invalid status", "status", "must be queued, running, completed or failed")
		}
		found, total, err := list(r.Context(), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/bulk-operations/export", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[exportRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusAccepted)(export(r.Context(), sent))
	})
	r.Get("/bulk-operations/{operation_id}", func(w http.ResponseWriter, r *http.Request) error {
		found, err := load(r.Context(), r.PathValue("operation_id"))
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(found.shown(), nil)
	})
	r.Get("/bulk-operations/{operation_id}/items", items)
}

func items(w http.ResponseWriter, r *http.Request) error {
	sent, err := httpapi.CheckedQuery[itemsQuery](r)
	if err != nil {
		return err
	}
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	outcome := httpapi.Trimmed(sent.Outcome)
	if outcome != "" && outcome != skippedItem && outcome != failedItem {
		return fault.Field("invalid outcome", "outcome", "must be skipped or failed")
	}
	found, err := load(r.Context(), r.PathValue("operation_id"))
	if err != nil {
		return err
	}
	report, total, err := found.report(r.Context(), outcome, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, report)
}
