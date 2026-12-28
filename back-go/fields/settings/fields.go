package settings

import (
	"context"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
)

const invalidField = "invalid field"

type CreateRequest struct {
	Key        string          `json:"key"`
	Label      string          `json:"label"`
	Type       string          `json:"field_type"`
	Required   bool            `json:"is_required,default"`
	Unique     bool            `json:"is_unique,default"`
	Searchable bool            `json:"is_searchable,default"`
	Personal   bool            `json:"is_personal,default"`
	Sensitive  bool            `json:"is_sensitive,default"`
	Config     any             `json:"config,default"`
	Options    []OptionRequest `json:"options,default"`
}

type UpdateRequest struct {
	Label      *string `json:"label"`
	Type       *string `json:"field_type"`
	Required   *bool   `json:"is_required"`
	Unique     *bool   `json:"is_unique"`
	Searchable *bool   `json:"is_searchable"`
	Personal   *bool   `json:"is_personal"`
	Sensitive  *bool   `json:"is_sensitive"`
	Config     *any    `json:"config"`
}

type OrderRequest struct {
	IDs []string `json:"ids"`
}

type snapshot struct {
	Label      string         `json:"label"`
	Type       string         `json:"field_type"`
	Required   bool           `json:"is_required"`
	Unique     bool           `json:"is_unique"`
	Searchable bool           `json:"is_searchable"`
	Personal   bool           `json:"is_personal"`
	Sensitive  bool           `json:"is_sensitive"`
	Active     bool           `json:"is_active"`
	Config     map[string]any `json:"config"`
}

func snapshotOf(known *field.Definition) snapshot {
	return snapshot{known.Label, known.TypeName(), known.Required, known.Unique, known.Searchable, known.Personal,
		known.Sensitive, known.Active, known.Config.JSON()}
}

func create(ctx context.Context, kind string, request CreateRequest) (*View, error) {
	m, err := manage(ctx, kind)
	if err != nil {
		return nil, err
	}
	return m.create(ctx, request)
}

func DefineForPlugin(ctx context.Context, plugin, kind string, request CreateRequest) (*View, error) {
	m, err := current(ctx, kind)
	if err != nil {
		return nil, err
	}
	permission := m.set.Entity.Action("update")
	if permission == "" {
		return nil, fault.Newf(fault.Forbidden, "field_definition_forbidden", "fields of %s cannot be defined by plugins", kind)
	}
	if err := access.Require(ctx, permission); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(strings.TrimSpace(request.Key), plugin+"_") {
		return nil, fault.Field(invalidField, "key", "must start with "+plugin+"_")
	}
	return m.create(ctx, request)
}

func (m *managed) create(ctx context.Context, request CreateRequest) (*View, error) {
	created, err := m.build(ctx, &request)
	if err != nil {
		return nil, err
	}
	if m.set.Find(created.Key) != nil {
		return nil, fault.Newf(fault.Conflict, codeKeyTaken, "a field with the key %s already exists", created.Key)
	}
	custom := 0
	for index := range m.set.Fields {
		if !m.set.Fields[index].Definition.System {
			custom++
		}
	}
	if custom >= mostCustom {
		return nil, fault.Newf(fault.Validation, "too_many_fields", "a record type can have at most %d custom fields", mostCustom)
	}
	changes, err := change.Between(nil, snapshotOf(created))
	if err != nil {
		return nil, err
	}
	return m.apply(ctx, operation{"created", created, map[string]any{"options": len(created.Options)}, changes,
		func(ctx context.Context, tx *database.Tx) error { return Insert(ctx, tx, created) }})
}

func (m *managed) build(ctx context.Context, request *CreateRequest) (*field.Definition, error) {
	var problems fault.Problems
	key := strings.TrimSpace(request.Key)
	switch {
	case !field.Identifier(key, longestKey):
		problems.Check("key", badKey)
	case m.set.Entity.Field(key) != nil:
		problems.Check("key", "is reserved by a system field")
	case m.set.Entity.Relation(key) != nil:
		problems.Check("key", "is reserved by a relationship of the record type")
	}
	usable := field.Identifier(key, longestKey)
	label, problem := Label(request.Label)
	problems.Check("label", problem)
	config, sound := parseConfig(request.Config, &problems)
	kind, typed := declaredType(strings.TrimSpace(request.Type), &config, sound, &problems)
	if !usable || label == "" || !sound || !typed {
		return nil, problems.Failure(invalidField)
	}
	created := &field.Definition{
		ID: clock.NewID(), RecordType: m.set.Entity.Type, Key: key, Label: label, Type: kind, Active: true, Config: config,
		Required: request.Required, Unique: request.Unique, Searchable: request.Searchable,
		Personal: request.Personal || request.Sensitive, Sensitive: request.Sensitive, Position: m.next(),
		Options: buildOptions(kind, request.Options, &problems),
	}
	problems = append(problems, Problems(m.registry, created)...)
	if len(problems) == 0 && created.IsFormula() {
		found, err := formulaProblems(ctx, m.registry, created)
		if err != nil {
			return nil, err
		}
		problems = found
	}
	return created, problems.Failure(invalidField)
}

func (m *managed) next() int {
	next := 0
	for index := range m.set.Fields {
		next = max(next, m.set.Fields[index].Position+1)
	}
	return next
}

func locked() error {
	return fault.New(fault.Validation, codeLocked, "only the label and the position of system fields can be changed")
}

func update(ctx context.Context, kind, id string, expected *time.Time, request UpdateRequest) (*View, error) {
	m, err := manage(ctx, kind)
	if err != nil {
		return nil, err
	}
	known, err := m.editable(id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, known.UpdatedAt); err != nil {
		return nil, err
	}
	if known.System != nil && (request.Type != nil || request.Required != nil || request.Unique != nil || request.Searchable != nil || request.Config != nil) {
		return nil, locked()
	}
	updated, err := m.revise(ctx, known, &request)
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(snapshotOf(known.Definition), snapshotOf(updated))
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return m.unchanged(known), nil
	}
	return m.apply(ctx, operation{"updated", updated, nil, changes, func(ctx context.Context, tx *database.Tx) error {
		if err := updateField(ctx, tx, updated); err != nil || updated.Unique == known.Unique {
			return err
		}
		return fields.RebuildUnique(ctx, tx, m.set.Entity, updated)
	}})
}

func (m *managed) revise(ctx context.Context, known *fields.Resolved, request *UpdateRequest) (*field.Definition, error) {
	updated := *known.Definition
	var problems fault.Problems
	if request.Label != nil {
		label, problem := Label(*request.Label)
		problems.Check("label", problem)
		updated.Label = label
	}
	if request.Type != nil {
		if err := retype(&updated, strings.TrimSpace(*request.Type), &problems); err != nil {
			return nil, err
		}
	}
	if request.Config != nil {
		reconfigure(known, &updated, *request.Config, &problems)
	}
	setFlags(&updated, request)
	if known.System == nil {
		problems = append(problems, Problems(m.registry, &updated)...)
	}
	if len(problems) == 0 && request.Config != nil && updated.IsFormula() {
		found, err := formulaProblems(ctx, m.registry, &updated)
		if err != nil {
			return nil, err
		}
		problems = found
	}
	if err := problems.Failure(invalidField); err != nil {
		return nil, err
	}
	if updated.Unique && !known.Unique {
		if repeated, err := fields.Duplicates(ctx, m.db, m.set.Entity, &updated); err != nil {
			return nil, err
		} else if repeated {
			return nil, fault.New(fault.Conflict, "duplicate_values", "existing records share values of this field, so it cannot be unique")
		}
	}
	return &updated, nil
}

func retype(updated *field.Definition, declared string, problems *fault.Problems) error {
	kind := field.Type(declared)
	switch {
	case (declared == field.Formula) != updated.IsFormula():
		return fault.Newf(fault.Validation, codeIncompatible, "a %s field cannot become %s", updated.TypeName(), declared)
	case declared == field.Formula:
		return nil
	case !kind.Known():
		problems.Check("field_type", "is not a known field type")
		return nil
	case !updated.Type.Becomes(kind):
		return fault.Newf(fault.Validation, codeIncompatible, "a %s field cannot become %s", updated.Type, kind)
	}
	updated.Type = kind
	return nil
}

func reconfigure(known *fields.Resolved, updated *field.Definition, written any, problems *fault.Problems) {
	if config, sound := parseConfig(written, problems); sound {
		updated.Config = config
	}
	switch formula := updated.Config.Result != ""; {
	case known.IsFormula() && formula:
		updated.Type = updated.Config.Result
	case known.IsFormula():
		problems.Check("config.expression", "is required for formula fields")
	case formula:
		problems.Check("config.expression", "is only accepted by formula fields")
	}
}

func setFlags(updated *field.Definition, request *UpdateRequest) {
	for _, flag := range []struct {
		place *bool
		value *bool
	}{
		{&updated.Required, request.Required}, {&updated.Unique, request.Unique}, {&updated.Searchable, request.Searchable},
		{&updated.Personal, request.Personal}, {&updated.Sensitive, request.Sensitive},
	} {
		if flag.value != nil {
			*flag.place = *flag.value
		}
	}
	updated.Personal = updated.Personal || updated.Sensitive
}

func activate(ctx context.Context, kind, id string, active bool) (*View, error) {
	m, err := manage(ctx, kind)
	if err != nil {
		return nil, err
	}
	known, err := m.editable(id)
	if err != nil {
		return nil, err
	}
	if known.System != nil {
		return nil, locked()
	}
	if known.Active == active {
		return m.unchanged(known), nil
	}
	updated := *known.Definition
	updated.Active = active
	verb := map[bool]string{true: "activated", false: "deactivated"}[active]
	return m.apply(ctx, operation{verb, &updated, nil, []change.Field{{Field: "is_active", Old: !active, New: active}},
		func(ctx context.Context, tx *database.Tx) error { return updateField(ctx, tx, &updated) }})
}

func arrange(ctx context.Context, kind string, request OrderRequest) ([]View, error) {
	m, err := manage(ctx, kind)
	if err != nil {
		return nil, err
	}
	known, keys := make([]string, len(m.set.Fields)), make([]string, len(m.set.Fields))
	named := map[string]string{}
	for index := range m.set.Fields {
		known[index], keys[index] = m.set.Fields[index].ID, m.set.Fields[index].Key
		named[known[index]] = keys[index]
	}
	ordered, err := arranged(request.IDs, known)
	if err != nil {
		return nil, err
	}
	if slices.Equal(ordered, known) {
		return views(m.registry, m.set), nil
	}
	moved := make([]string, len(ordered))
	for index, id := range ordered {
		moved[index] = named[id]
	}
	entity := m.set.Entity
	err = m.commit(ctx, func(ctx context.Context, tx *database.Tx) error {
		return reorder(ctx, tx, "field_definitions", "record_type", entity.Type, ordered)
	}, change.Mutation{
		Type:    "field.reordered",
		Payload: map[string]any{"record_type": entity.Type, "keys": moved},
		Changes: []change.Field{{Field: "order", Old: keys, New: moved}},
	})
	if err != nil {
		return nil, err
	}
	set, err := fields.Current(ctx, m.db, entity)
	return views(m.registry, set), err
}
