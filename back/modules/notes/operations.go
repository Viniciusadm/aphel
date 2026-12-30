package notes

import (
	"context"

	"aphel/contracts/notes"
	"aphel/field"
	"aphel/module"
)

type writer struct{}

func (writer) Create(ctx context.Context, wanted notes.Note) (string, error) {
	request := notes.New{RecordType: wanted.Type, RecordID: wanted.ID, Body: wanted.Body, Pinned: wanted.Pinned, ParentID: wanted.ParentID}
	if wanted.Visibility != nil {
		visibility := notes.Visibility(*wanted.Visibility)
		request.Visibility = &visibility
	}
	created, err := create(ctx, request)
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

func object(properties map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "required": required}
}

func ofType(name string) map[string]any { return map[string]any{"type": name} }

var (
	anyObject = map[string]any{"type": "object"}
	listInput = object(map[string]any{
		"record_type": ofType("string"), "record_id": ofType("string"),
		"page":     map[string]any{"type": "integer", "minimum": 1},
		"per_page": map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
	}, "record_type", "record_id")
	createInput = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"record_type": ofType("string"),
			"record_id":   map[string]any{"type": "string", "format": "uuid"},
			"body":        map[string]any{"type": "string", "minLength": 1, "description": "The note, in the organization's language"},
			"pinned":      ofType("boolean"),
		},
		"required":             []string{"record_type", "record_id", "body"},
		"additionalProperties": false,
	}
)

var operations = []any{
	module.Handle(notes.List, module.Spec{
		Description: "Notes of a record visible to the actor: { record_type, record_id, page?, per_page? } -> { data, total }",
		Effect:      module.Reads, AI: true, Labels: field.Localized("Record notes", "Notas do registro"), Input: listInput, Output: anyObject,
	}, func(ctx context.Context, wanted notes.Listed) (*notes.Page, error) {
		offset, limit := wanted.Bounds()
		found, total, err := list(ctx, listQuery{RecordType: wanted.RecordType, RecordID: wanted.RecordID}, offset, limit)
		return &notes.Page{Data: found, Total: total}, err
	}),
	module.Handle(notes.Get, module.Spec{Description: "One note: { id }", Effect: module.Reads},
		func(ctx context.Context, chosen notes.Chosen) (*notes.View, error) { return get(ctx, chosen.ID) }),
	module.Handle(notes.Create, module.Spec{
		Description: "Create a note on a record: { record_type, record_id, body, visibility?: team|private, pinned? }",
		Effect:      module.Writes, Durable: true, AI: true, Labels: field.Localized("Add a note to a record", "Criar nota no registro"),
		Input: createInput, Output: anyObject,
	}, create),
	module.Handle(notes.Update, module.Spec{Description: "Edit a note: { id, body?, visibility?, pinned? }", Effect: module.Writes, Durable: true},
		func(ctx context.Context, wanted notes.Change) (*notes.View, error) {
			return update(ctx, wanted.ID, notes.Changes{Body: wanted.Body, Visibility: wanted.Visibility, Pinned: wanted.Pinned}, nil)
		}),
	module.Handle(notes.Pin, module.Spec{Description: "Pin or unpin a note: { id, pinned }", Effect: module.Writes, Durable: true},
		func(ctx context.Context, wanted notes.Pinned) (*notes.View, error) {
			return pin(ctx, wanted.ID, wanted.Pinned)
		}),
	module.Handle(notes.Delete, module.Spec{Description: "Delete a note: { id }", Effect: module.Writes, Durable: true},
		func(ctx context.Context, chosen notes.Chosen) (*notes.Deleted, error) {
			return &notes.Deleted{Deleted: true}, remove(ctx, chosen.ID)
		}),
}
