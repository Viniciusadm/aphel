package automations

import (
	"context"
	"encoding/json"
	"maps"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

type bound struct {
	*module.OperationEntry
	binding    *module.AutomationBinding
	properties []string
	required   []string
}

func operationActions(ctx context.Context) ([]*automation.Action, error) {
	declared, err := module.Extensions[*module.OperationEntry](ctx)
	if err != nil {
		return nil, err
	}
	var actions []*automation.Action
	for _, operation := range declared {
		if operation.Spec.Automation == nil {
			continue
		}
		known := &bound{OperationEntry: operation, binding: operation.Spec.Automation}
		var schema struct {
			Properties map[string]any `json:"properties,default"`
			Required   []string       `json:"required,default"`
		}
		if err := payload.Convert(known.binding.Config, &schema); err != nil {
			return nil, err
		}
		known.properties, known.required = sortedKeys(schema.Properties), schema.Required
		actions = append(actions, known.action())
	}
	return actions, nil
}

func (b *bound) action() *automation.Action {
	return &automation.Action{
		Key: b.binding.Action, Label: b.binding.Label, Description: b.Spec.Description, Config: b.binding.Config,
		Supports: b.supports, Check: b.check, Execute: b.execute,
		RetrySafe: func(map[string]any) bool { return b.Spec.Idempotent },
		Permissions: func(entity *record.Entity, _ map[string]any) []access.Permission {
			needed := []access.Permission{b.Spec.Permission}
			if b.binding.Permission != "" {
				needed = append(needed, entity.Action(string(b.binding.Permission)))
			}
			return needed
		},
	}
}

func (b *bound) supports(entity *record.Entity) bool {
	return automation.Automatable(entity) &&
		(b.binding.Trait == "" || b.binding.CustomRecords && entity.Custom != nil || entity.Has(b.binding.Trait))
}

func (b *bound) check(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	validation.OnlyKeys(config, b.properties...)
	for _, key := range b.required {
		if automation.Text(config, key) == "" {
			validation.Problem(key, "is required")
		}
	}
	if b.binding.Reference == nil {
		return nil
	}
	id := automation.Text(config, b.binding.Reference.Field)
	if id == "" {
		return nil
	}
	return validation.Reference(ctx, b.binding.Reference.Field, b.binding.Reference.Kind, id)
}

func (b *bound) execute(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
	for _, key := range b.required {
		if automation.Text(config, key) == "" {
			return nil, refused(key + " is required")
		}
	}
	input := maps.Clone(config)
	if input == nil {
		input = map[string]any{}
	}
	input["record_type"], input["record_id"] = step.Record.Type, step.Record.ID
	written, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	_, err = b.Invoke(ctx, written)
	return config, err
}
