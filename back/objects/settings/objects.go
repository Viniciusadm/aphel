package settings

import (
	"context"
	"fmt"
	"maps"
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
	fieldsettings "aphel/fields/settings"
	"aphel/objects"
	"aphel/payload"
	"aphel/record"
	"aphel/tenant"
)

const (
	invalidObject = "invalid custom object"
	mostObjects   = 50
	titleLabel    = "Nome"
	stagedTrait   = "workflow.staged"
	stageKey      = "stage"
	stageLabel    = "Etapa"
)

type AdminView struct {
	objects.View
	Records int `json:"record_count"`
}

type CreateRequest struct {
	Key         string  `json:"key"`
	Singular    string  `json:"label_singular"`
	Plural      string  `json:"label_plural"`
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
	Color       *string `json:"color"`
	Owned       *bool   `json:"owner_enabled"`
}

type UpdateRequest struct {
	Singular    *string                  `json:"label_singular"`
	Plural      *string                  `json:"label_plural"`
	Description payload.Optional[string] `json:"description"`
	Icon        payload.Optional[string] `json:"icon"`
	Color       payload.Optional[string] `json:"color"`
	TitleKey    *string                  `json:"title_field_key"`
	Owned       *bool                    `json:"owner_enabled"`
	Staged      *bool                    `json:"staged"`
	Active      *bool                    `json:"is_active"`
}

type OrderRequest struct {
	Keys []string `json:"keys"`
}

type Managed struct {
	Module   string
	Declared *objects.Declaration
	Internal bool
	Reach    *access.Reach
}

var definitions = &crud.Resource[objects.Object]{
	Table: objects.Objects,
	Type:  "custom_object",
	Event: "custom_object",
	Payload: func(object *objects.Object) any {
		return map[string]any{"key": object.Key, "record_type": object.RecordType()}
	},
	Save: func(ctx context.Context, tx *database.Tx, object *objects.Object) error {
		if err := seed(ctx, tx, object); err != nil {
			return err
		}
		return objects.Bump(ctx, tx)
	},
}

func seed(ctx context.Context, tx *database.Tx, object *objects.Object) error {
	entity, err := objects.Entity(object, &objects.Schema{})
	if err != nil {
		return err
	}
	return fields.Seed(ctx, tx, []*record.Entity{entity}, nil)
}

func administrator(ctx context.Context) (*database.DB, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return tenant.DB(ctx)
}

func recordCounts(ctx context.Context, q database.Querier) (map[string]int, error) {
	return counted(ctx, q, "SELECT object_id, COUNT(*) FROM custom_records WHERE deleted_at IS NULL GROUP BY object_id")
}

func counted(ctx context.Context, q database.Querier, statement string) (map[string]int, error) {
	totals := map[string]int{}
	_, err := database.All(ctx, q, func(row database.Row) (id string, err error) {
		var total int
		err = row.Scan(&id, &total)
		totals[id] = total
		return id, err
	}, statement)
	return totals, err
}

func list(ctx context.Context) ([]AdminView, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := recordCounts(ctx, db)
	if err != nil {
		return nil, err
	}
	known, err := objects.List(ctx, db)
	views := make([]AdminView, len(known))
	for index := range known {
		views[index] = AdminView{objects.ViewOf(&known[index]), counts[known[index].ID]}
	}
	return views, err
}

func find(ctx context.Context, q database.Querier, key string) (*objects.Object, int, error) {
	object, err := objects.Objects.First(ctx, q, "WHERE `key` = ?", strings.TrimSpace(key))
	if err != nil {
		return nil, 0, err
	}
	if object == nil {
		return nil, 0, objects.NotFound()
	}
	total, err := database.First(ctx, q, database.Value[int], "SELECT COUNT(*) FROM custom_records WHERE deleted_at IS NULL AND object_id = ?", object.ID)
	if err != nil {
		return nil, 0, err
	}
	return object, *total, nil
}

func get(ctx context.Context, key string) (*AdminView, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	object, total, err := find(ctx, db, key)
	if err != nil {
		return nil, err
	}
	return &AdminView{objects.ViewOf(object), total}, nil
}

func (r *CreateRequest) object() (*objects.Object, error) {
	var problems fault.Problems
	key := strings.TrimSpace(r.Key)
	if !objects.ValidKey(key) {
		problems.Check("key", "must have up to 40 lowercase letters or underscores and start with a letter")
	}
	object := &objects.Object{
		ID: clock.NewID(), Key: key, TitleKey: objects.DefaultTitleKey, Active: true, Owned: r.Owned == nil || *r.Owned,
		Singular: label(r.Singular, "label_singular", &problems), Plural: label(r.Plural, "label_plural", &problems),
		Description: optional(r.Description, descriptionProblem, "description", &problems), Icon: optional(r.Icon, iconProblem, "icon", &problems),
		Color: color(r.Color, &problems),
	}
	return object, problems.Failure(invalidObject)
}

func Create(ctx context.Context, request CreateRequest, managed *Managed) (*AdminView, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	object, err := request.object()
	if err != nil {
		return nil, err
	}
	existing, err := objects.List(ctx, db)
	if err != nil {
		return nil, err
	}
	unmanaged := 0
	for index := range existing {
		known := &existing[index]
		if known.Key == object.Key {
			return nil, fault.Newf(fault.Conflict, "custom_object_key_taken", "a custom object with the key %s already exists", object.Key)
		}
		if known.Module == nil {
			unmanaged++
		}
		object.Position = max(object.Position, known.Position+1)
	}
	var reach *access.Reach
	if managed != nil {
		object.Module, object.Declared, object.Internal, reach = &managed.Module, managed.Declared, managed.Internal, managed.Reach
	} else if unmanaged >= mostObjects {
		return nil, fault.Newf(fault.Validation, "too_many_custom_objects",
			"the organization can have at most %d custom objects; objects managed by modules and plugins are not counted", mostObjects)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	object.CreatedBy = &scope.UserID
	if err := definitions.Create(ctx, object, prepareNew(object, reach, true)); err != nil {
		return nil, err
	}
	return &AdminView{View: objects.ViewOf(object)}, nil
}

func prepareNew(object *objects.Object, reach *access.Reach, titled bool) crud.Step {
	return func(ctx context.Context, tx *database.Tx) ([]change.Field, error) {
		if err := grantDefaults(ctx, tx, object.RecordType(), reach); err != nil {
			return nil, err
		}
		staged := []change.Field{{Field: "staged", New: isStaged(object)}}
		entity, err := objects.Entity(object, &objects.Schema{})
		if err != nil || entity.Storage != record.Dynamic || !titled {
			return staged, err
		}
		return staged, fieldsettings.Insert(ctx, tx, &field.Definition{
			ID: clock.NewID(), RecordType: entity.Type, Key: objects.DefaultTitleKey, Label: titleLabel, Type: field.Text,
			Required: true, Searchable: true, Active: true, Position: len(entity.Fields),
		})
	}
}

func grantDefaults(ctx context.Context, tx *database.Tx, kind string, reach *access.Reach) error {
	_, err := database.Exec(ctx, tx, "INSERT IGNORE INTO role_permissions (role_id, permission, scope) "+
		"SELECT r.id, CONCAT(?, '.', p.action), COALESCE(?, IF(r.`key` = 'manager', 'team', 'own')) "+
		"FROM roles r JOIN (SELECT 'read' AS action UNION ALL SELECT 'create' UNION ALL SELECT 'update' "+
		"UNION ALL SELECT 'delete' UNION ALL SELECT 'archive' UNION ALL SELECT 'export') p "+
		"WHERE r.is_system = TRUE AND (r.`key` = 'manager' OR (r.`key` = 'member' AND p.action <> 'export'))", kind, reach)
	return err
}

func isStaged(object *objects.Object) bool {
	_, staged := object.Declared.Traits()[stagedTrait]
	return staged
}

func stagedDeclaration(object *objects.Object) *objects.Declaration {
	return &objects.Declaration{
		"key": object.Key, "label": object.Singular, "label_plural": object.Plural,
		"traits": map[string]any{stagedTrait: map[string]any{"stage_field": stageKey}},
	}
}

func unmanaged(object *objects.Object) error {
	if object.Module == nil {
		return nil
	}
	return fault.Newf(fault.Conflict, "custom_object_managed_by_module",
		"the custom object %s is managed by the %s module and cannot be changed here", object.Key, *object.Module)
}

func (r *UpdateRequest) apply(object *objects.Object, problems *fault.Problems) {
	if r.Singular != nil {
		object.Singular = label(*r.Singular, "label_singular", problems)
	}
	if r.Plural != nil {
		object.Plural = label(*r.Plural, "label_plural", problems)
	}
	if r.Description.Set {
		object.Description = optional(r.Description.Value, descriptionProblem, "description", problems)
	}
	if r.Icon.Set {
		object.Icon = optional(r.Icon.Value, iconProblem, "icon", problems)
	}
	if r.Color.Set {
		object.Color = color(r.Color.Value, problems)
	}
	if r.Owned != nil {
		object.Owned = *r.Owned
	}
	if r.Active != nil {
		object.Active = *r.Active
	}
	if r.Staged != nil {
		object.Declared = nil
		if *r.Staged {
			object.Declared = stagedDeclaration(object)
		}
	}
}

func titleField(known *fields.Resolved) bool {
	return known != nil && known.Custom() && known.Definition.Active && slices.Contains([]field.Type{field.Text, field.Email, field.Phone, field.URL}, known.Type)
}

func update(ctx context.Context, key string, expected *time.Time, request UpdateRequest) (*AdminView, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	before, total, err := find(ctx, db, key)
	if err != nil {
		return nil, err
	}
	if err := unmanaged(before); err != nil {
		return nil, err
	}
	if err := definitions.CheckVersion(expected, before); err != nil {
		return nil, err
	}
	after := *before
	var problems fault.Problems
	request.apply(&after, &problems)
	entity, err := objects.Entity(before, &objects.Schema{})
	if err != nil {
		return nil, err
	}
	set, err := fields.Current(ctx, db, entity)
	if err != nil {
		return nil, err
	}
	var title *fields.Resolved
	if request.TitleKey != nil && strings.TrimSpace(*request.TitleKey) != before.TitleKey {
		after.TitleKey = strings.TrimSpace(*request.TitleKey)
		if title = set.Find(after.TitleKey); !titleField(title) {
			problems.Check("title_field_key", "must be an active custom text, e-mail, phone or URL field of the object")
		}
	}
	if err := problems.Failure(invalidObject); err != nil {
		return nil, err
	}
	staged := isStaged(&after)
	if len(definitions.Table.Changes(before, &after)) == 0 && staged == isStaged(before) {
		return &AdminView{objects.ViewOf(before), total}, nil
	}
	err = definitions.Update(ctx, before, &after, func(ctx context.Context, tx *database.Tx) (changes []change.Field, err error) {
		if staged != isStaged(before) {
			changes = append(changes, change.Field{Field: "staged", Old: !staged, New: staged})
		}
		if staged && set.Find(stageKey) == nil {
			err = fieldsettings.Insert(ctx, tx, &field.Definition{
				ID: clock.NewID(), RecordType: after.RecordType(), Key: stageKey, Label: stageLabel, Type: field.Text, Active: true, Position: len(set.Fields),
			})
		}
		if err == nil && title != nil {
			err = refreshTitles(ctx, tx, &after, title.ID)
		}
		return changes, err
	})
	return &AdminView{objects.ViewOf(&after), total}, err
}

func refreshTitles(ctx context.Context, tx *database.Tx, object *objects.Object, fieldID string) error {
	_, err := database.Exec(ctx, tx, "UPDATE custom_records r LEFT JOIN custom_field_values v ON v.record_type = ? AND v.record_id = r.id AND v.field_id = ? "+
		"SET r.title = LEFT(COALESCE(v.value_text, ''), 255) WHERE r.object_id = ?", object.RecordType(), fieldID, object.ID)
	return err
}

func remove(ctx context.Context, key string) error {
	db, err := administrator(ctx)
	if err != nil {
		return err
	}
	object, total, err := find(ctx, db, key)
	if err != nil {
		return err
	}
	if err := unmanaged(object); err != nil {
		return err
	}
	if total > 0 {
		return fault.New(fault.Conflict, "custom_object_has_records", "a custom object with records cannot be deleted; deactivate it instead")
	}
	kind := object.RecordType()
	touching, err := objects.Relationships.Select(ctx, db, "WHERE from_type = ? OR to_type = ? ORDER BY created_at, id", kind, kind)
	if err != nil {
		return err
	}
	return definitions.Delete(ctx, object, func(ctx context.Context, tx *database.Tx) ([]change.Field, error) {
		for index := range touching {
			if err := dropRelationship(ctx, tx, &touching[index], false); err != nil {
				return nil, err
			}
		}
		if err := clearType(ctx, tx, kind); err != nil {
			return nil, err
		}
		return []change.Field{{Field: "staged", Old: isStaged(object)}}, objects.Bump(ctx, tx)
	})
}

func arrange(ctx context.Context, request OrderRequest) ([]objects.View, error) {
	db, err := administrator(ctx)
	if err != nil {
		return nil, err
	}
	known, err := objects.List(ctx, db)
	if err != nil {
		return nil, err
	}
	ids, old := map[string]string{}, make([]string, len(known))
	for index, object := range known {
		ids[object.Key], old[index] = object.ID, object.Key
	}
	ordered := make([]string, 0, len(known))
	missing := maps.Clone(ids)
	for _, key := range request.Keys {
		if _, waiting := missing[key]; waiting {
			ordered = append(ordered, ids[key])
			delete(missing, key)
		}
	}
	if len(missing) > 0 || len(ordered) != len(request.Keys) {
		return nil, fault.Field("invalid order", "keys", "must list every custom object key exactly once")
	}
	if len(ordered) == 0 {
		return []objects.View{}, nil
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if _, err := database.Exec(ctx, tx, fmt.Sprintf("UPDATE custom_objects SET position = FIELD(id, %s) - 1", database.Marks(len(ordered))), database.Arguments(ordered)...); err != nil {
			return err
		}
		if err := objects.Bump(ctx, tx); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: definitions.Type, ID: ordered[0]}, Type: "custom_object.reordered",
			Payload: map[string]any{"keys": request.Keys}, Changes: []change.Field{{Field: "order", Old: old, New: request.Keys}},
		})
	})
	if err != nil {
		return nil, err
	}
	known, err = objects.List(ctx, db)
	views := make([]objects.View, len(known))
	for index := range known {
		views[index] = objects.ViewOf(&known[index])
	}
	return views, err
}
