package wasm_runtime

import (
	"context"
	"encoding/json"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/payload"
	"aphel/record"
)

const codeUnavailable = "plugin_unavailable"

func running(ctx context.Context) ([]*catalog.Plugin, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(current.Plugins), func(plugin *catalog.Plugin) bool { return !plugin.HasBackend() && plugin.Failure() == "" }), nil
}

func appliesTo(kinds []string) func(*record.Entity) bool {
	if len(kinds) == 0 {
		return automation.Automatable
	}
	return automation.Of(kinds...)
}

func wordsOf(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func actions(ctx context.Context) ([]*automation.Action, error) {
	plugins, err := running(ctx)
	var found []*automation.Action
	for _, plugin := range plugins {
		for index := range plugin.Manifest.Actions {
			found = append(found, action(plugin, &plugin.Manifest.Actions[index]))
		}
	}
	return found, err
}

func triggers(ctx context.Context) ([]*automation.Trigger, error) {
	plugins, err := running(ctx)
	var found []*automation.Trigger
	for _, plugin := range plugins {
		for _, emitted := range plugin.Manifest.Emits {
			found = append(found, trigger(plugin.Manifest, &emitted))
		}
	}
	return found, err
}

func trigger(plugin *manifest.Manifest, emitted *manifest.Emit) *automation.Trigger {
	built := automation.OnEvent(plugin.EventType(emitted.Name), emitted.Label, wordsOf(emitted.Description))
	built.Supports = appliesTo(emitted.RecordTypes)
	built.Candidates = func(ctx context.Context, event *change.Event) ([]automation.Candidate, error) {
		if event.Record == nil {
			return nil, nil
		}
		registry, err := module.Registry(ctx)
		if err != nil {
			return nil, err
		}
		if entity := registry.Find(event.Record.Type); entity == nil || !built.Supports(entity) {
			return nil, nil
		}
		return automation.Single(built.Key, event, *event.Record), nil
	}
	return built
}

func inputSchema(input *manifest.Input) map[string]any {
	schema := map[string]any{"type": "string", "title": input.Label}
	switch input.Kind {
	case "number", "boolean":
		schema["type"] = input.Kind
	case "select":
		schema["enum"] = append([]string{}, input.Options...)
	}
	return schema
}

func accepts(input *manifest.Input, value any) bool {
	switch known := value.(type) {
	case string:
		return input.Kind != "number" && input.Kind != "boolean" && (input.Kind != "select" || slices.Contains(input.Options, known))
	case bool:
		return input.Kind == "boolean"
	case int64, uint64, float64, json.Number:
		return input.Kind == "number"
	}
	return false
}

func configOf(declared *manifest.Action) map[string]any {
	properties, required := map[string]any{}, []string{}
	for index := range declared.Inputs {
		input := &declared.Inputs[index]
		properties[input.Key] = inputSchema(input)
		if input.Required {
			required = append(required, input.Key)
		}
	}
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

func action(plugin *catalog.Plugin, declared *manifest.Action) *automation.Action {
	return &automation.Action{
		Key: plugin.Manifest.EventType(declared.Key), Label: declared.Label, Description: wordsOf(declared.Description), Config: configOf(declared),
		Supports:    appliesTo(declared.RecordTypes),
		Permissions: func(*record.Entity, map[string]any) []access.Permission { return nil },
		RetrySafe:   func(map[string]any) bool { return declared.RetrySafe },
		Check: func(_ context.Context, validation *automation.Validation, config map[string]any) error {
			checkInputs(declared, validation, config)
			return nil
		},
		Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
			return execute(ctx, plugin.Key, declared.Key, step, config)
		},
	}
}

func checkInputs(declared *manifest.Action, validation *automation.Validation, config map[string]any) {
	for _, key := range sortedKeys(config) {
		if !slices.ContainsFunc(declared.Inputs, func(input manifest.Input) bool { return input.Key == key }) {
			validation.Problem(key, "is not an input of this action")
		}
	}
	for index := range declared.Inputs {
		input := &declared.Inputs[index]
		value := config[input.Key]
		if value == nil && input.Required {
			validation.Problem(input.Key, "is required")
		} else if value != nil && !accepts(input, value) {
			validation.Problem(input.Key, "must be a valid "+input.Kind)
		}
	}
}

func execute(ctx context.Context, key, name string, step *automation.Step, config map[string]any) (any, error) {
	plugin, err := catalog.Enabled(ctx, key)
	if err != nil {
		return nil, err
	}
	if plugin == nil || !plugin.HasBackend() && plugin.Failure() == "" {
		return nil, fault.Newf(fault.Unavailable, codeUnavailable, "the plugin %s is not installed or is disabled", key)
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	input, err := payload.Encode(config)
	if err != nil {
		return nil, err
	}
	data, err := payload.Encode(step.Data)
	if err != nil {
		return nil, err
	}
	return guest.OnAction(ctx, plugin, step.ID, &guest.ActionCall{
		Name: name, Input: string(input), RecordType: step.Record.Type, RecordID: step.Record.ID, Record: string(data),
		AutomationID: step.AutomationID, RunID: step.RunID, Actor: guest.ActorIn(scope),
	})
}
