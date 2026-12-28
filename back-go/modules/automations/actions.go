package automations

import (
	"context"
	"maps"
	"slices"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/objects"
	"aphel/record"
	"aphel/records"
)

const taskType = "tasks.task"

var taskFields = []string{"title", "activity_type_id", "status", "priority", "due_at", "completed_at", "owner_id", "duration_minutes", "description"}

func refused(message string) error { return fault.New(fault.Validation, "", message) }

func updates(entity *record.Entity, _ map[string]any) []access.Permission {
	return []access.Permission{entity.Action("update")}
}

func sortedKeys(values map[string]any) []string {
	return append([]string{}, slices.Sorted(maps.Keys(values))...)
}

func creation(app *module.App, kind string) access.Permission {
	if app.Custom(kind) {
		return access.Permission(kind + ".create")
	}
	if declared, known := app.Entity(kind); known {
		return declared.Action("create")
	}
	return ""
}

func needed(ctx context.Context, action *automation.Action, entity *record.Entity, config map[string]any) (permissions []access.Permission, err error) {
	if action.Creates != nil {
		app, err := module.From(ctx)
		if err != nil {
			return nil, err
		}
		permissions = append(permissions, creation(app, action.Creates(config)))
	}
	if action.Permissions != nil {
		permissions = append(permissions, action.Permissions(entity, config)...)
	}
	return slices.DeleteFunc(permissions, func(permission access.Permission) bool { return permission == "" }), nil
}

func always(map[string]any) bool { return true }

func writable(ctx context.Context, kind string) (*record.Entity, *fields.Set, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, nil, err
	}
	set, err := fields.Visible(ctx, entity)
	if err == nil && !records.Changeable(entity) {
		err = refused("automations cannot change " + kind + " records this way")
	}
	return entity, set, err
}

func bodyOf(set *fields.Set, kind string, values map[string]any) (*records.Input, error) {
	body, custom := record.Values{}, record.Values{}
	for key, value := range values {
		known := set.Find(key)
		switch {
		case known == nil:
			return nil, refused(key + " is not a field of " + kind + " records")
		case known.System != nil:
			body[key] = value
		default:
			custom[key] = value
		}
	}
	if len(custom) > 0 {
		body[fields.CustomPrefix] = custom
	}
	return records.InputFrom(body)
}

func updateRecord(ctx context.Context, step *automation.Step, values map[string]any) error {
	entity, set, err := writable(ctx, step.Record.Type)
	if err != nil {
		return err
	}
	input, err := bodyOf(set, entity.Type, values)
	if err != nil {
		return err
	}
	return records.Update(ctx, entity, step.Record.ID, input)
}

var updateFields = &automation.Action{
	Key: automation.UpdateFields, Label: "Atualizar campos", Description: "Changes system or custom fields of the record; values accept templates and `null` clears a field",
	Config:   objectSchema(map[string]any{"values": map[string]any{"type": "object", "additionalProperties": true}}, "values"),
	Supports: automation.Automatable, Permissions: updates, RetrySafe: always,
	Check: func(_ context.Context, validation *automation.Validation, config map[string]any) error {
		validation.OnlyKeys(config, "values")
		validation.Values(config["values"], "values", validation.Fields)
		values, _ := config["values"].(map[string]any)
		if validation.Entity.Type != taskType {
			return nil
		}
		for _, key := range sortedKeys(values) {
			if known := validation.Fields.Find(key); known != nil && known.System != nil && !slices.Contains(taskFields, key) {
				validation.Problem("values."+key, "cannot be changed by an automation on tasks")
			}
		}
		return nil
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		values, given := config["values"].(map[string]any)
		if !given {
			return nil, refused("values must be an object")
		}
		return map[string]any{"updated_fields": sortedKeys(values)}, updateRecord(ctx, step, values)
	},
}

func ownerOf(step *automation.Step, config map[string]any) (map[string]any, error) {
	owner, err := step.User(config["owner"])
	if owner == "" {
		return map[string]any{"owner_id": nil}, err
	}
	return map[string]any{"owner_id": owner}, err
}

var assignOwner = &automation.Action{
	Key: automation.AssignOwner, Label: "Atribuir responsável", Description: "Sets the owner of the record to a fixed user or to the user stored in a user field",
	Config: objectSchema(map[string]any{"owner": automation.UserSchema()}, "owner"),
	Supports: func(entity *record.Entity) bool {
		return automation.Automatable(entity) && entity.Type != taskType
	},
	Permissions: updates, RetrySafe: always,
	Check: func(ctx context.Context, validation *automation.Validation, config map[string]any) error {
		validation.OnlyKeys(config, "owner")
		if validation.Fields.Find("owner_id") == nil {
			validation.Problem("", "this record type has no owner")
			return nil
		}
		written, given := config["owner"]
		if !given {
			validation.Problem("owner", "is required")
			return nil
		}
		if written == nil {
			written = map[string]any{}
		}
		return validation.User(ctx, written, "owner")
	},
	Describe: func(_ context.Context, step *automation.Step, config map[string]any) (any, error) {
		return ownerOf(step, config)
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		values, err := ownerOf(step, config)
		if err != nil {
			return nil, err
		}
		return values, updateRecord(ctx, step, values)
	},
}

var createRelated = &automation.Action{
	Key: automation.CreateRelatedRecord, Label: "Criar registro relacionado",
	Description: "Creates a record of another type (contact, company, deal or custom object) with templated values and optionally links it through a relationship of the current record",
	Config: objectSchema(map[string]any{
		"record_type":  map[string]any{"type": "string"},
		"values":       map[string]any{"type": "object", "additionalProperties": true},
		"relationship": map[string]any{"type": "string", "description": "Relationship key on the current record"},
	}, "record_type", "values"),
	Supports: automation.Automatable,
	Permissions: func(entity *record.Entity, config map[string]any) []access.Permission {
		if automation.Text(config, "relationship") == "" {
			return nil
		}
		return updates(entity, config)
	},
	Creates: func(config map[string]any) string { return automation.Text(config, "record_type") },
	Check:   checkRelated,
	Execute: createRelatedRecord,
}

func checkRelated(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	validation.OnlyKeys(config, "record_type", "values", "relationship")
	kind := automation.Text(config, "record_type")
	if kind == "" {
		validation.Problem("record_type", "is required")
		return nil
	}
	app, err := module.From(ctx)
	if err != nil {
		return err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return err
	}
	target := registry.Find(kind)
	if declared, _ := app.Entity(kind); kind == taskType || !app.Custom(kind) && !automation.Automatable(declared) {
		validation.Problem("record_type", "must be contact, company, deal or a custom object (use create_task for tasks)")
		return nil
	}
	if target == nil {
		validation.Problem("record_type", "is not available")
		return nil
	}
	set, err := fields.Visible(ctx, target)
	if err != nil {
		return err
	}
	validation.Values(config["values"], "values", set)
	if relation := automation.Text(config, "relationship"); relation != "" && !linkable(validation.Entity, relation) {
		validation.Problem("relationship", "is not a relationship of this record type")
	}
	return nil
}

func linkable(entity *record.Entity, key string) bool {
	return slices.ContainsFunc(entity.Relations, func(relation record.Relation) bool {
		return relation.Key == key && slices.ContainsFunc(relation.Paths, func(path record.Path) bool { return path.Kind == record.Relationship })
	})
}

func createRelatedRecord(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
	kind := automation.Text(config, "record_type")
	if kind == "" {
		return nil, refused("record_type is required")
	}
	values, given := config["values"].(map[string]any)
	if !given {
		return nil, refused("values must be an object")
	}
	target, set, err := writable(ctx, kind)
	if err != nil {
		return nil, err
	}
	input, err := bodyOf(set, kind, values)
	if err != nil {
		return nil, err
	}
	id, err := records.Create(ctx, target, input)
	if err != nil {
		return nil, err
	}
	if relation := automation.Text(config, "relationship"); relation != "" {
		if err := objects.Link(ctx, step.Record, relation, id); err != nil {
			return nil, err
		}
	}
	return map[string]any{"record_type": kind, "record_id": id}, nil
}
