package record

import (
	"context"
	"slices"

	"aphel/change"
	"aphel/database"
)

type Mode int

const (
	Creating Mode = iota
	Updating
)

type Values = map[string]any

type Draft struct {
	Entity *Entity
	Record change.Ref
	Mode   Mode
	Before *Snapshot
	Values Values
	Custom Values
	Links  Values
	Extra  any
	Events []string
}

type Snapshot struct {
	Record change.Ref `json:"-"`
	Values Values     `json:"values"`
	Custom Values     `json:"custom_fields"`
	Beside any        `json:"-"`
}

type Write struct {
	Entity  *Entity
	Record  change.Ref
	Mode    Mode
	Changes []change.Field
	Values  Values
	Extra   any
	Events  []string
	Then    WriteHook
}

func (w *Write) Changed(field string) *change.Field {
	return find(w.Changes, func(changed *change.Field) bool { return changed.Field == field })
}

func (w *Write) Touches(fields ...string) bool {
	return slices.ContainsFunc(w.Changes, func(changed change.Field) bool { return slices.Contains(fields, changed.Field) })
}

type (
	DraftHook  func(ctx context.Context, tx *database.Tx, draft *Draft) error
	WriteHook  func(ctx context.Context, tx *database.Tx, write *Write) error
	RemoveHook func(ctx context.Context, tx *database.Tx, entity *Entity, record change.Ref) error
	ShowHook   func(ctx context.Context, entity *Entity, items []Values) error
)

type Hooks struct {
	Priority   int
	Types      []string
	Saving     DraftHook
	Validating WriteHook
	Saved      WriteHook
	Committed  WriteHook
	Archiving  RemoveHook
	Deleting   RemoveHook
	Deleted    RemoveHook
	Purged     RemoveHook
	Restored   RemoveHook
	Showing    ShowHook
}

func (h *Hooks) Cover(kind string) bool { return len(h.Types) == 0 || slices.Contains(h.Types, kind) }
