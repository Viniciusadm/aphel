package reminders

import (
	"net/http"

	"aphel/contracts/notifications"
	"aphel/contracts/reminders"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
)

const (
	notice   = "reminder"
	tasksURL = "/tasks"

	deliverJob  = "reminders.deliver"
	dueTodayJob = "reminders.tasks_due_today"
)

var Module = module.Module{
	Key:         "reminders",
	Name:        "Reminders",
	Description: "Reminders before a task is due, the morning notice of tasks due today and standalone reminders linked to a record",
	After:       []string{"tasks"},
	Routes:      routes,
	Tables:      []string{"reminders"},
	Contracts:   []module.Contract{reminders.Contract},
	Jobs:        map[string]jobs.Handler{deliverJob: deliverDue, dueTodayJob: announceToday},
	Schedules: []jobs.Schedule{
		{Kind: deliverJob, Cron: "0 * * * * *", MaxAttempts: 1},
		{Kind: dueTodayJob, Cron: "0 */5 * * * *", MaxAttempts: 1},
	},
	Extensions: append([]any{
		notifications.Definition{Kind: notice, Channels: notifications.Channels, EmailByDefault: true, PushByDefault: true},
		&notifications.Texts{
			Headline: func(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
				return locale.Pick("Lembrete", "Reminder"), view.Kind == notice
			},
			DefaultPath: func(view *notifications.View) (string, bool) { return tasksURL, view.Kind == notice },
		},
	}, operations...),
	Migrations: []module.Migration{{Version: 1, Description: "create reminders", File: "0001_create_reminders.sql"}},
}

func routes(r *httpapi.Group) {
	r.Get("/reminders", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[reminders.Listed](r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), wanted, page.Offset(), page.Size)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/reminders", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[reminders.New](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	})
	r.Get("/reminders/{reminder_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("reminder_id")))
	})
	r.Patch("/reminders/{reminder_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("reminder_id"), &request, expected))
	})
	r.Delete("/reminders/{reminder_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("reminder_id")))
	})
}
