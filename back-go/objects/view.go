package objects

import (
	"context"
	"net/http"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/database"
	"aphel/fields"
	fieldsettings "aphel/fields/settings"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"
	"aphel/table"
	"aphel/tenant"
)

type View struct {
	Traits      record.Traits       `json:"traits"`
	ID          string              `json:"id"`
	Key         string              `json:"key"`
	RecordType  string              `json:"record_type"`
	Singular    string              `json:"label_singular"`
	Plural      string              `json:"label_plural"`
	Description *string             `json:"description"`
	Icon        *string             `json:"icon"`
	Color       *string             `json:"color"`
	TitleKey    string              `json:"title_field_key"`
	Owned       bool                `json:"owner_enabled"`
	Active      bool                `json:"is_active"`
	Position    int                 `json:"position"`
	Module      *string             `json:"module_key"`
	Internal    bool                `json:"is_internal"`
	Permissions []access.Permission `json:"permissions"`
	CreatedAt   clock.Moment        `json:"created_at"`
	UpdatedAt   clock.Moment        `json:"updated_at"`
}

type RelationView struct {
	Key          string  `json:"key"`
	Label        string  `json:"label"`
	Target       string  `json:"target_type"`
	Single       bool    `json:"single"`
	Relationship *string `json:"relationship_key"`
}

type SchemaView struct {
	Object    View                  `json:"object"`
	Fields    *fieldsettings.Schema `json:"fields"`
	Relations []RelationView        `json:"relations"`
	Path      string                `json:"records_path"`
	Events    []string              `json:"events"`
}

func ViewOf(object *Object) View {
	view := View{
		Traits: object.traits(), ID: object.ID, Key: object.Key, RecordType: object.RecordType(), Singular: object.Singular, Plural: object.Plural,
		Description: object.Description, Icon: object.Icon, Color: object.Color, TitleKey: object.TitleKey, Owned: object.Owned, Active: object.Active,
		Position: object.Position, Module: object.Module, Internal: object.Internal, CreatedAt: object.CreatedAt, UpdatedAt: object.UpdatedAt,
	}
	for _, action := range Actions {
		view.Permissions = append(view.Permissions, object.Permission(action))
	}
	return view
}

func listVisible(ctx context.Context) ([]View, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	schema, err := SchemaOf(ctx)
	if err != nil {
		return nil, err
	}
	found := []View{}
	for index := range schema.Objects {
		if object := &schema.Objects[index]; object.Active && scope.Has(object.Permission("read")) {
			found = append(found, ViewOf(object))
		}
	}
	return found, nil
}

func opened(ctx context.Context, r *http.Request) (*Object, *record.Entity, error) {
	object, entity, err := declared(ctx, r)
	if err == nil && entity.Storage != record.Dynamic {
		err = records.Unsupported(entity, "use the generic entity record routes for this storage backend")
	}
	return object, entity, err
}

func declared(ctx context.Context, r *http.Request) (*Object, *record.Entity, error) {
	schema, err := SchemaOf(ctx)
	if err != nil {
		return nil, nil, err
	}
	key := r.PathValue("key")
	object := schema.active(func(known *Object) bool { return known.Key == key })
	if object == nil {
		return nil, nil, NotFound()
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity := registry.Find(object.RecordType())
	if entity == nil {
		if entity, err = Entity(object, schema); err != nil {
			return nil, nil, err
		}
	}
	return object, entity, nil
}

func describe(ctx context.Context, object *Object, entity *record.Entity) (*SchemaView, error) {
	known, err := fieldsettings.SchemaOf(ctx, entity.Type)
	if err != nil {
		return nil, err
	}
	schema, err := SchemaOf(ctx)
	if err != nil {
		return nil, err
	}
	view := &SchemaView{Object: ViewOf(object), Fields: known, Relations: []RelationView{}, Path: "/api/v1/objects/" + object.Key + "/records"}
	for index := range entity.Relations {
		relation := &entity.Relations[index]
		added := RelationView{Key: relation.Key, Label: relation.Labels.Text(), Target: relation.Target, Single: relation.Join() != nil}
		if linked := schema.resolve(relation); linked != nil {
			added.Relationship = &linked.Key
		}
		view.Relations = append(view.Relations, added)
	}
	for _, verb := range []string{"created", "updated", "deleted", "archived", "unarchived"} {
		view.Events = append(view.Events, entity.Events(verb))
	}
	return view, nil
}

type row struct {
	ID         string        `db:"id,key"`
	Title      string        `db:"title"`
	OwnerID    *string       `db:"owner_id"`
	CreatedBy  *string       `db:"created_by"`
	ArchivedAt *clock.Moment `db:"archived_at"`
	CreatedAt  clock.Moment  `db:"created_at"`
	UpdatedAt  clock.Moment  `db:"updated_at"`
}

var rows = table.New[row](RecordsTable)

func show(ctx context.Context, entity *record.Entity, ids []string) ([]record.Values, error) {
	if len(ids) == 0 {
		return []record.Values{}, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	stored, err := rows.Select(ctx, db, "WHERE id IN ("+database.Marks(len(ids))+")", database.Arguments(ids)...)
	if err != nil {
		return nil, err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	custom, err := set.Values(ctx, db, ids)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(stored, func(left, right row) int { return slices.Index(ids, left.ID) - slices.Index(ids, right.ID) })
	items := make([]record.Values, len(stored))
	for index, known := range stored {
		values := custom[known.ID]
		if values == nil {
			values = record.Values{}
		}
		items[index] = record.Values{
			"id": known.ID, "record_type": entity.Type, titleField: known.Title, ownerField: known.OwnerID, "created_by": known.CreatedBy, "archived_at": known.ArchivedAt,
			"created_at": known.CreatedAt, "updated_at": clock.Instant{Time: known.UpdatedAt.Time}, fields.CustomPrefix: values,
		}
	}
	return items, records.Show(ctx, entity, items)
}

func showOne(ctx context.Context, entity *record.Entity, id string) (any, error) {
	items, err := show(ctx, entity, []string{id})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, missing()
	}
	return items[0], nil
}

func read(ctx context.Context, entity *record.Entity, written string) (any, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(entity.Read); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, missing()
	}
	if visible, err := query.Visible(ctx, db, entity, id); err != nil {
		return nil, err
	} else if !visible {
		return nil, missing()
	}
	return showOne(ctx, entity, id)
}
