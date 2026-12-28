package entities

import (
	"context"

	"aphel/access"
	"aphel/module"
	"aphel/record"
)

type Permissions struct {
	Read    access.Permission  `json:"read"`
	Create  *access.Permission `json:"create"`
	Update  *access.Permission `json:"update"`
	Archive *access.Permission `json:"archive"`
	Delete  *access.Permission `json:"delete"`
	Export  *access.Permission `json:"export"`
}

type Reach struct {
	Read   bool `json:"read"`
	Create bool `json:"create"`
	Update bool `json:"update"`
}

type View struct {
	Key         string             `json:"key"`
	Type        string             `json:"record_type"`
	Storage     record.Storage     `json:"storage"`
	Title       *string            `json:"title_field"`
	Labels      any                `json:"labels"`
	Singular    any                `json:"singular_labels"`
	Traits      record.Traits      `json:"traits"`
	Indexes     []record.Index     `json:"indexes"`
	References  []record.Reference `json:"references"`
	Bulk        []string           `json:"bulk_fields"`
	Permissions Permissions        `json:"permissions"`
	Access      Reach              `json:"access"`
}

func list(ctx context.Context) ([]View, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	state, err := app.State(ctx)
	if err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	found := []View{}
	for _, entity := range registry.All() {
		if entity.Module != "" && !state.Enabled(entity.Module) {
			continue
		}
		view := viewOf(app, entity, scope)
		if view.Access.Read || view.Access.Create || scope.Has(access.SettingsManage) {
			found = append(found, view)
		}
	}
	return found, nil
}

func viewOf(app *module.App, entity *record.Entity, scope *access.Scope) View {
	permissions := Permissions{
		Read: entity.Read, Create: action(app, entity, "create"), Update: action(app, entity, "update"),
		Archive: action(app, entity, "archive"), Delete: action(app, entity, "delete"), Export: action(app, entity, "export"),
	}
	holds := func(permission *access.Permission) bool { return permission != nil && scope.Has(*permission) }
	view := View{
		Key: entity.Name(), Type: entity.Type, Storage: entity.Storage, Labels: entity.PluralLabels(),
		Traits: entity.Traits, Indexes: listed(entity.Indexes), References: listed(entity.References), Bulk: listed(entity.Bulk), Permissions: permissions,
		Access: Reach{Read: scope.Has(entity.Read), Create: holds(permissions.Create), Update: holds(permissions.Update)},
	}
	if labels := entity.SingularLabels(); len(labels) > 0 {
		view.Singular = labels
	}
	if entity.Title != "" {
		view.Title = &entity.Title
	}
	return view
}

func action(app *module.App, entity *record.Entity, name string) *access.Permission {
	permission := entity.Action(name)
	if permission == "" || entity.Custom == nil && app.Owner(permission) == "" {
		return nil
	}
	return &permission
}

func listed[T any](items []T) []T { return append([]T{}, items...) }
