package tasks

import (
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/merges"
	"aphel/contracts/notifications"
	"aphel/contracts/remote_calendar"
	"aphel/contracts/tasks"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/query"
	"aphel/record"
)

var Module = module.Module{
	Key:         "tasks",
	Name:        "Tasks",
	Description: "Tasks, logged tasks, activity types, calendar and activity inbox",
	Contracts:   []module.Contract{tasks.Contract},
	Routes:      routes,
	Tables:      []string{"tasks", "task_links", "task_recurrences", "task_types", "task_calendar_connections", "task_calendar_links"},
	Entities:    []*record.Entity{typeEntity, entity},
	Permissions: []access.Definition{
		{Permission: crm.ReadTasks, RecordScoped: true},
		{Permission: crm.CreateTasks, RecordScoped: true},
		{Permission: crm.UpdateTasks, RecordScoped: true},
		{Permission: crm.DeleteTasks, RecordScoped: true},
		{Permission: "tasks.export", RecordScoped: true},
	},
	Jobs:      map[string]jobs.Handler{syncAllJob: syncEveryone, syncJob: syncOne, pushJob: pushOne},
	Schedules: []jobs.Schedule{{Kind: syncAllJob, Cron: "0 */5 * * * *"}},
	Consumers: []outbox.Consumer{{
		Name: "tasks.calendar_export", Consume: exportToCalendars,
		Accepts: func(event string) bool {
			return event == eventCreated || event == eventUpdated || event == eventDeleted
		},
	}},
	Public: []change.PublicEvent{
		{Type: eventCreated, Resource: tasks.Resource, Description: "An activity was created"},
		{Type: eventUpdated, Resource: tasks.Resource, Description: "Fields of an activity changed", Previous: &change.Previous{Changes: true}},
		{Type: eventCompleted, Resource: tasks.Resource, Description: "An activity was completed"},
		{Type: eventReopened, Resource: tasks.Resource, Description: "A completed activity was reopened"},
		{Type: eventDeleted, Resource: tasks.Resource, Description: "An activity was deleted", Deleted: true},
	},
	Extensions: append(append([]any{
		tasks.Writer(writer{}), tasks.TypeReader(writer{}), tasks.Meetings(meetings{}), tasks.Transactions(transactions{}), tasks.Reminders(reminders{}),
		tasks.ReportSubjects(reports{}), remote_calendar.Calendars(remoteCalendars{}), merges.References(merged{}), configuration.Section(section{}),
		&configuration.References{Kind: tasks.ActivityType, PackageKeys: packageKeys, Keys: typeKeys}, typeReference, purged, loader, followedSource, assignedSource,
		noticeTexts, noticeKind(noticeAssigned), noticeKind(tasks.NoticeTaskDue), notifications.DigestSource(openTasksDue), contextSource, calendarSource,
		timelineSource, privacySource, pendingSource, summarySource, rankingWidget, taskCompleted, createTask, completingHook,
	}, completingForPlugins...), operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create activity types", File: "0001_create_task_types.sql"},
		{Version: 2, Description: "create tasks", File: "0002_create_activities.sql"},
		{Version: 3, Description: "create task calendar sync", File: "0003_calendar_sync.sql"},
	},
}

type typeQuery struct {
	WithInactive *bool   `query:"include_inactive"`
	Search       *string `query:"search"`
}

func routes(r *httpapi.Group) {
	taskRoutes(r)
	typeRoutes(r)
}

func taskRoutes(r *httpapi.Group) {
	r.Get("/tasks", func(w http.ResponseWriter, r *http.Request) error {
		filter, page, err := query.FromRequest(r)
		if err != nil {
			return err
		}
		wanted, err := httpapi.CheckedQuery[listQuery](r)
		if err != nil {
			return err
		}
		items, total, err := list(r.Context(), wanted, filter)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, items)
	})
	r.Post("/tasks", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[createRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request.input()))
	})
	r.Get("/tasks/inbox", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[inboxQuery](r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(openInbox(r.Context(), wanted))
	})
	r.Get("/tasks/{activity_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("activity_id")))
	})
	r.Patch("/tasks/{activity_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateRequest](w, r)
		if err != nil {
			return err
		}
		input := request.input()
		input.Expected = expected
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("activity_id"), input))
	})
	r.Delete("/tasks/{activity_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("activity_id")))
	})
	for path, wanted := range map[string]action{"/tasks/{activity_id}/complete": completing, "/tasks/{activity_id}/reopen": reopening} {
		r.Post(path, func(w http.ResponseWriter, r *http.Request) error {
			return httpapi.Respond(w, http.StatusOK)(act(r.Context(), r.PathValue("activity_id"), wanted))
		})
	}
}

func typeRoutes(r *httpapi.Group) {
	r.Get("/activity-types", func(w http.ResponseWriter, r *http.Request) error {
		wanted, err := httpapi.CheckedQuery[typeQuery](r)
		if err != nil {
			return err
		}
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		found, err := searchTypes(r.Context(), wanted)
		if err != nil {
			return err
		}
		from := min(page.Offset(), len(found))
		return httpapi.AnswerPage(w, page, len(found), append([]activityType{}, found[from:min(from+page.Size, len(found))]...))
	})
	r.Post("/activity-types", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[createTypeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createType(r.Context(), request))
	})
	r.Put("/activity-types/order", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[orderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(reorderTypes(r.Context(), request.IDs))
	})
	r.Get("/activity-types/{activity_type_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(getType(r.Context(), r.PathValue("activity_type_id")))
	})
	r.Patch("/activity-types/{activity_type_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[updateTypeRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(updateType(r.Context(), r.PathValue("activity_type_id"), request, expected))
	})
	for path, active := range map[string]bool{"/activity-types/{activity_type_id}/activate": true, "/activity-types/{activity_type_id}/deactivate": false} {
		r.Post(path, func(w http.ResponseWriter, r *http.Request) error {
			return httpapi.Respond(w, http.StatusOK)(setTypeActive(r.Context(), r.PathValue("activity_type_id"), active))
		})
	}
}
