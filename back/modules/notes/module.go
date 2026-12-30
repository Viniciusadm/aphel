package notes

import (
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/dashboard"
	"aphel/contracts/merges"
	"aphel/contracts/notes"
	"aphel/httpapi"
	"aphel/module"
)

const (
	canRead   access.Permission = "notes.read"
	canCreate access.Permission = "notes.create"
	canUpdate access.Permission = "notes.update"
	canDelete access.Permission = "notes.delete"

	noteType = "notes.note"
)

var (
	everyone = []string{"admin", "manager", "member"}
	public   = change.PublicResource{Key: noteType, Schema: "NoteResponse"}
)

var Module = module.Module{
	Key:         "notes",
	Name:        "Notes",
	Description: "Notes attached to records, with mentions and private notes",
	After:       []string{"timeline", "search", "followers", "dashboard", "privacy", "automations", "duplicates"},
	Routes:      routes,
	Tables:      []string{"notes"},
	Permissions: []access.Definition{
		{Permission: canRead, RecordScoped: true, Roles: everyone},
		{Permission: canCreate, RecordScoped: true, Roles: everyone},
		{Permission: canUpdate, RecordScoped: true, Roles: everyone},
		{Permission: canDelete, RecordScoped: true, Roles: everyone},
	},
	Public: []change.PublicEvent{
		{Type: eventCreated, Resource: public, Description: "A note was created"},
		{Type: eventUpdated, Resource: public, Description: "A note was edited"},
		{Type: eventDeleted, Resource: public, Description: "A note was deleted", Deleted: true},
	},
	Extensions: append([]any{
		notes.Writer(writer{}), merges.References(merged{}), dashboard.EventScope(activity{}), purged, contextSource, followedSource, privacySource, timelineSource,
		searchContent, loader, mentionKind, mentionSource, mentionTexts, noteCreated, createNote,
	}, operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create notes", File: "0001_create_notes.sql"},
		{Version: 2, Description: "add note threads", File: "0002_add_note_threads.sql"},
	},
}

type listQuery struct {
	RecordType string  `query:"record_type"`
	RecordID   string  `query:"record_id"`
	ParentID   *string `query:"parent_id"`
}

func routes(r *httpapi.Group) {
	r.Get("/notes", func(w http.ResponseWriter, r *http.Request) error {
		page, err := httpapi.Pagination(r)
		if err != nil {
			return err
		}
		query, err := httpapi.CheckedQuery[listQuery](r)
		if err != nil {
			return err
		}
		found, total, err := list(r.Context(), query, page.Offset(), page.Size)
		if err != nil {
			return err
		}
		return httpapi.AnswerPage(w, page, total, found)
	})
	r.Post("/notes", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[notes.New](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(create(r.Context(), request))
	})
	r.Get("/notes/{note_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(get(r.Context(), r.PathValue("note_id")))
	})
	r.Patch("/notes/{note_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[notes.Changes](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(update(r.Context(), r.PathValue("note_id"), request, expected))
	})
	r.Delete("/notes/{note_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, remove(r.Context(), r.PathValue("note_id")))
	})
	r.Post("/notes/{note_id}/pin", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(pin(r.Context(), r.PathValue("note_id"), true))
	})
	r.Post("/notes/{note_id}/unpin", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(pin(r.Context(), r.PathValue("note_id"), false))
	})
	r.Post("/notes/{note_id}/restore", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(restore(r.Context(), r.PathValue("note_id")))
	})
}
