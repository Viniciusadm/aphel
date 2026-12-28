package views

import (
	"context"

	"aphel/module"
	"aphel/query"
)

const (
	View  = "views.view"
	Saved = "saved_views.view"
)

var Contract = module.Contract{Name: "views", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: View, Kind: module.ReferenceKey, Description: "A saved record view"},
	{Key: "views.reader", Kind: module.ExtensionPointKey, Description: "Scoped saved view definitions"},
}}

type Visibility string

const (
	Private      Visibility = "private"
	Team         Visibility = "team"
	Organization Visibility = "organization"
)

func (Visibility) Choices() []string { return []string{"private", "team", "organization"} }

type Type string

const (
	Table    Type = "table"
	Kanban   Type = "kanban"
	Calendar Type = "calendar"
)

func (Type) Choices() []string { return []string{"table", "kanban", "calendar"} }

type Snapshot struct {
	ID         string
	RecordType string
	Name       string
	Filter     *query.Filter
	Sort       []query.Sort
	Settings   map[string]any
}

type Reader interface {
	Visible(ctx context.Context, id string) (*Snapshot, error)
}

func Visible(ctx context.Context, id string) (*Snapshot, error) {
	reader, enabled, err := module.Provider[Reader](ctx)
	if err != nil || !enabled {
		return nil, err
	}
	return reader.Visible(ctx, id)
}
