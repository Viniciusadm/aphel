package record_layouts

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/clock"
	"aphel/crud"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/record"
	"aphel/table"
	"aphel/tenant"
)

const layoutKind = "form_layout"

type Stored struct {
	ID         string       `db:"id,key"`
	RecordType string       `db:"record_type,fixed"`
	Context    Context      `db:"context,fixed"`
	FormLayout FormLayout   `db:"layout,audit"`
	UpdatedBy  *string      `db:"updated_by"`
	CreatedAt  clock.Moment `db:"created_at,fixed"`
	UpdatedAt  clock.Moment `db:"updated_at"`
}

type Response struct {
	RecordType string        `json:"record_type"`
	Context    Context       `json:"context"`
	FormLayout *FormLayout   `json:"layout"`
	Custom     bool          `json:"is_custom"`
	UpdatedBy  *string       `json:"updated_by"`
	UpdatedAt  *clock.Moment `json:"updated_at"`
}

type SaveRequest struct {
	FormLayout FormLayout `json:"layout"`
}

var (
	layouts  = table.New[Stored]("form_layouts")
	resource = &crud.Resource[Stored]{Table: layouts, Type: layoutKind, Event: layoutKind, Payload: func(stored *Stored) any {
		return map[string]any{"record_type": stored.RecordType, "context": stored.Context}
	}}
)

func (s *Stored) response() *Response {
	s.FormLayout.normalized()
	return &Response{s.RecordType, s.Context, &s.FormLayout, true, s.UpdatedBy, &s.UpdatedAt}
}

func stored(ctx context.Context, kind string, wanted Context) (*Stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return layouts.First(ctx, db, "WHERE record_type = ? AND context = ?", kind, wanted)
}

func every(ctx context.Context) ([]Stored, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return layouts.Select(ctx, db, "ORDER BY record_type, FIELD(context, 'create', 'edit', 'view')")
}

func target(ctx context.Context, kind, written string) (*record.Entity, Context, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, "", err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, "", err
	}
	wanted := Context(written)
	if !slices.Contains(wanted.Choices(), written) {
		return nil, "", fault.New(fault.NotFound, "layout_context_not_found", "layout context must be create, edit or view")
	}
	return entity, wanted, nil
}

func read(ctx context.Context, kind, written string) (*Response, error) {
	entity, wanted, err := target(ctx, kind, written)
	if err != nil {
		return nil, err
	}
	known, err := stored(ctx, entity.Type, wanted)
	if err != nil || known == nil {
		return &Response{RecordType: entity.Type, Context: wanted}, err
	}
	return known.response(), nil
}

func manageable(ctx context.Context, kind, written string) (*access.Scope, *record.Entity, Context, error) {
	entity, wanted, err := target(ctx, kind, written)
	if err != nil {
		return nil, nil, "", err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, nil, "", err
	}
	return scope, entity, wanted, scope.Require(access.SettingsManage)
}

func save(ctx context.Context, kind, written string, request SaveRequest) (*Response, error) {
	scope, entity, wanted, err := manageable(ctx, kind, written)
	if err != nil {
		return nil, err
	}
	set, err := fields.All(ctx, entity)
	if err != nil {
		return nil, err
	}
	layout := request.FormLayout
	problems, err := layout.check(ctx, set, wanted)
	if err != nil {
		return nil, err
	}
	fields.SortProblems(problems)
	if err := problems.Failure("invalid layout"); err != nil {
		return nil, err
	}
	layout.normalized()
	if wanted == creating {
		layout.complete(set)
	}
	current, err := stored(ctx, entity.Type, wanted)
	if err != nil {
		return nil, err
	}
	next, write := &Stored{ID: clock.NewID(), RecordType: entity.Type, Context: wanted}, layouts.Insert
	if current != nil {
		*next, write = *current, layouts.Update
	}
	next.FormLayout, next.UpdatedBy = layout, &scope.UserID
	changes := layouts.Changes(current, next)
	if current != nil && len(changes) == 0 {
		return current.response(), nil
	}
	layouts.Touch(next, clock.Now(), current == nil)
	return next.response(), resource.Act(ctx, "updated", next, changes, write)
}

func reset(ctx context.Context, kind, written string) error {
	_, entity, wanted, err := manageable(ctx, kind, written)
	if err != nil {
		return err
	}
	current, err := stored(ctx, entity.Type, wanted)
	if err != nil || current == nil {
		return err
	}
	return resource.Act(ctx, "reset", current, layouts.Changes(current, nil), layouts.Delete)
}
