package automations

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/automation"
	"aphel/database"
	"aphel/modules/automations/flow"
	"aphel/secrets"
)

type hiddenValue struct {
	step  string
	name  string
	value string
}

func extractSecrets(ctx context.Context, definition, previous *flow.Definition) ([]hiddenValue, error) {
	actions, err := automation.Actions(ctx)
	if err != nil {
		return nil, err
	}
	var extracted []hiddenValue
	for index := range definition.Steps {
		step := &definition.Steps[index]
		known := actionOf(actions, step)
		config := step.Settings()
		if known == nil || len(known.Secrets) == 0 || config == nil {
			continue
		}
		for _, name := range known.Secrets {
			written, given := config[name]
			delete(config, name)
			value, isText := written.(string)
			switch {
			case isText && strings.TrimSpace(value) != "":
				extracted = append(extracted, hiddenValue{step.ID, name, strings.TrimSpace(value)})
				config[configuredFlag(name)] = true
			case given && written == nil:
				extracted = append(extracted, hiddenValue{step: step.ID, name: name})
				config[configuredFlag(name)] = false
			default:
				config[configuredFlag(name)] = previous != nil && wasConfigured(previous.Step(step.ID), name)
			}
		}
	}
	return extracted, nil
}

func configuredFlag(name string) string { return name + "_configured" }

func wasConfigured(step *flow.Step, name string) bool {
	if step == nil {
		return false
	}
	configured, _ := step.Settings()[configuredFlag(name)].(bool)
	return configured
}

func storeSecrets(ctx context.Context, tx *database.Tx, id string, hidden []hiddenValue) error {
	for _, kept := range hidden {
		key := automation.SecretKey(id, kept.step, kept.name)
		if kept.value == "" {
			if err := secrets.Remove(ctx, tx, key); err != nil {
				return err
			}
			continue
		}
		if err := secrets.Store(ctx, tx, key, kept.value); err != nil {
			return err
		}
	}
	return nil
}

func actionOf(actions []*automation.Action, step *flow.Step) *automation.Action {
	if step.Kind != flow.Action {
		return nil
	}
	at := slices.IndexFunc(actions, func(known *automation.Action) bool { return known.Key == step.Action })
	if at < 0 {
		return nil
	}
	return actions[at]
}

func restoreFlags(actions []*automation.Action, definition, previous *flow.Definition) {
	for index := range definition.Steps {
		step := &definition.Steps[index]
		known := actionOf(actions, step)
		if known == nil || len(known.Secrets) == 0 {
			continue
		}
		if step.Config == nil {
			step.Config = map[string]any{}
		}
		config := step.Settings()
		if config == nil {
			continue
		}
		for _, name := range known.Secrets {
			config[configuredFlag(name)] = previous != nil && wasConfigured(previous.Step(step.ID), name)
		}
	}
}
