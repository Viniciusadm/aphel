package privacy

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/exports"
	"aphel/contracts/notifications"
	contract "aphel/contracts/privacy"
	"aphel/fault"
	"aphel/files"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/payload"
)

const requestsLink = "/data/privacy?tab=requests"

var Module = module.Module{
	Key:         "privacy",
	Name:        "Privacy",
	Description: "Privacy (LGPD): personal data subjects, data subject requests and retention policies",
	Routes:      routes,
	Tables:      []string{"retention_policies", "retention_runs"},
	Contracts:   []module.Contract{contract.Contract},
	Permissions: []access.Definition{{Permission: access.PrivacyManage, Roles: []string{"admin"}}},
	Jobs: map[string]jobs.Handler{
		runKind: runRequest, retentionKind: runScheduled, retentionRunKind: runRetention, sweepKind: sweepRuns,
	},
	Schedules: []jobs.Schedule{
		{Kind: retentionKind, Cron: "0 0 4 * * *", MaxAttempts: 2},
		{Kind: sweepKind, Cron: "0 */15 * * * *", MaxAttempts: 1},
	},
	Extensions: []any{files.Reference{Table: "privacy_requests", Column: "file_id", Generated: files.Restricted}, notices, headlines},
	Migrations: []module.Migration{
		{Version: 1, Description: "create privacy", File: "0001_create_privacy.sql"},
		{Version: 2, Description: "privacy progress", File: "0002_privacy_progress.sql"},
	},
}

var notices = &notifications.Source{
	Key:     "privacy",
	Accepts: func(event string) bool { return event == requestCompleted || event == requestFailed },
	Intents: func(ctx context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		sent := map[string]any{}
		if err := payload.Decode(event.Payload, &sent); err != nil {
			return nil, err
		}
		if sent["kind"] != string(contract.Export) {
			return nil, nil
		}
		kind := exports.ReadyNotification
		if event.Type == requestFailed {
			kind = exports.FailedNotification
		}
		return notifications.JobIntents(ctx, event, kind, requestsLink, map[string]any{"privacy_request_id": sent["request_id"]})
	},
}

func aboutExport(view *notifications.View) bool {
	return view.Data["privacy_request_id"] != nil && (view.Kind == exports.ReadyNotification || view.Kind == exports.FailedNotification)
}

var headlines = &notifications.Texts{
	Headline: func(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
		if view.Kind == exports.FailedNotification {
			return locale.Pick("Sua exportação falhou", "Your export failed"), aboutExport(view)
		}
		return locale.Pick("Sua exportação está pronta", "Your export is ready"), aboutExport(view)
	},
	ActionLabel: func(view *notifications.View, locale mail.Locale) (string, bool) {
		return locale.Pick("Ver solicitações", "View requests"), aboutExport(view)
	},
}

type searchRequest struct {
	Term string `json:"term"`
}

type requestsQuery struct {
	Status *string `query:"status"`
}

type runsQuery struct {
	PolicyID *string `query:"policy_id"`
}

func (q *requestsQuery) status() (status, error) {
	wanted := status(httpapi.Trimmed(q.Status))
	if wanted != "" && !slices.Contains([]status{pending, processing, completed, failed, cancelled}, wanted) {
		return "", fault.Field("invalid privacy request", "status", "must be pending, processing, completed, failed or cancelled")
	}
	return wanted, nil
}

func (q *runsQuery) policy() (string, error) {
	written := httpapi.Trimmed(q.PolicyID)
	if written == "" {
		return "", nil
	}
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return "", fault.Field("invalid privacy request", "policy_id", "must be a UUID")
	}
	return id, nil
}

func private(w http.ResponseWriter, value any, err error) error {
	if err == nil {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	return httpapi.Respond(w, http.StatusOK)(value, err)
}

func routes(r *httpapi.Group) {
	r.Post("/privacy/subjects/search", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[searchRequest](w, r)
		if err != nil {
			return err
		}
		found, err := search(r.Context(), sent.Term)
		return private(w, found, err)
	})
	r.Get("/privacy/catalog", func(w http.ResponseWriter, r *http.Request) error {
		found, err := describe(r.Context())
		return private(w, found, err)
	})
	r.Get("/privacy/requests", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.CheckedQuery[requestsQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := asked.status()
		if err != nil {
			return err
		}
		found, total, err := listRequests(r.Context(), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/privacy/requests", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[creation](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), &sent))
	})
	r.Get("/privacy/requests/{request_id}", func(w http.ResponseWriter, r *http.Request) error {
		found, err := get(r.Context(), r.PathValue("request_id"))
		return private(w, found, err)
	})
	r.Post("/privacy/requests/{request_id}/execute", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusAccepted)(execute(r.Context(), r.PathValue("request_id")))
	})
	r.Post("/privacy/requests/{request_id}/cancel", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(cancel(r.Context(), r.PathValue("request_id")))
	})
	r.Get("/privacy/requests/{request_id}/download", func(w http.ResponseWriter, r *http.Request) error {
		file, content, err := download(r.Context(), r.PathValue("request_id"))
		if err != nil {
			return err
		}
		defer content.Close()
		w.Header().Set("Content-Disposition", files.Disposition(file.Name))
		w.Header().Set("Cache-Control", "private, no-store")
		files.Stream(w, r, file.Type, file.Size, content)
		return nil
	})
	retentionRoutes(r)
}

func retentionRoutes(r *httpapi.Group) {
	r.Get("/privacy/retention-policies", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listPolicies(r.Context()))
	})
	r.Post("/privacy/retention-policies", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[sentPolicy](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createPolicy(r.Context(), &sent))
	})
	r.Patch("/privacy/retention-policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		sent, err := httpapi.Body[changedPolicy](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updatePolicy(r.Context(), r.PathValue("policy_id"), &sent))
	})
	r.Delete("/privacy/retention-policies/{policy_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, deletePolicy(r.Context(), r.PathValue("policy_id")))
	})
	r.Post("/privacy/retention-policies/{policy_id}/preview", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(previewPolicy(r.Context(), r.PathValue("policy_id")))
	})
	r.Post("/privacy/retention-policies/{policy_id}/enable", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(enablePolicy(r.Context(), r.PathValue("policy_id"), true))
	})
	r.Post("/privacy/retention-policies/{policy_id}/disable", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(enablePolicy(r.Context(), r.PathValue("policy_id"), false))
	})
	r.Post("/privacy/retention-policies/{policy_id}/run", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusAccepted)(requestRun(r.Context(), r.PathValue("policy_id")))
	})
	r.Get("/privacy/retention-runs", func(w http.ResponseWriter, r *http.Request) error {
		asked, err := httpapi.CheckedQuery[runsQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := asked.policy()
		if err != nil {
			return err
		}
		found, total, err := listRuns(r.Context(), wanted, page)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
}
