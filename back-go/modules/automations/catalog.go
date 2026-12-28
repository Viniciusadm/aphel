package automations

import (
	"context"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/module"
	"aphel/modules/automations/flow"
	"aphel/record"
)

type described struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	RecordTypes []string `json:"record_types"`
	Custom      bool     `json:"custom_objects"`
}

type describedTrigger struct {
	described
	Manual    bool `json:"manual"`
	TimeBased bool `json:"time_based"`
	Options   any  `json:"options_schema"`
}

type describedAction struct {
	described
	Secrets []string `json:"secret_fields"`
	Config  any      `json:"config_schema"`
}

type limits struct {
	Steps      int `json:"max_steps"`
	Depth      int `json:"max_chain_depth"`
	PerRecord  int `json:"runs_per_record_limit"`
	Window     int `json:"runs_per_record_window_minutes"`
	Poll       int `json:"wait_until_poll_minutes"`
	MinCadence int `json:"min_schedule_interval_minutes"`
}

type offered struct {
	Triggers []describedTrigger `json:"triggers"`
	Actions  []describedAction  `json:"actions"`
	Roots    []string           `json:"template_roots"`
	Paths    []string           `json:"trigger_paths"`
	Limits   limits             `json:"limits"`
}

func describe(key, label, description string, supports func(*record.Entity) bool, seen []*record.Entity) described {
	shown := described{Key: key, Label: label, Description: description, RecordTypes: []string{}}
	for _, entity := range seen {
		if supported(supports, entity) {
			shown.RecordTypes = append(shown.RecordTypes, entity.Type)
			shown.Custom = shown.Custom || entity.Custom != nil
		}
	}
	return shown
}

func catalog(ctx context.Context) (*offered, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if err := scope.Require(automation.Manage); err != nil {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var seen []*record.Entity
	for _, entity := range registry.All() {
		if scope.Has(entity.Read) {
			seen = append(seen, entity)
		}
	}
	triggers, err := automation.Triggers(ctx)
	if err != nil {
		return nil, err
	}
	actions, err := automation.Actions(ctx)
	if err != nil {
		return nil, err
	}
	shown := &offered{
		Triggers: []describedTrigger{}, Actions: []describedAction{}, Roots: flow.Roots, Paths: flow.TriggerPaths,
		Limits: limits{flow.MostSteps, deepestChain, mostPerRecord, windowMinutes, pollMinutes, flow.ShortestCadence},
	}
	for _, known := range triggers {
		shown.Triggers = append(shown.Triggers, describedTrigger{
			describe(known.Key, known.Label, known.Description, known.Supports, seen), known.Key == automation.Manual, known.TimeBased, known.Schema(),
		})
	}
	for _, known := range actions {
		shown.Actions = append(shown.Actions, describedAction{
			describe(known.Key, known.Label, known.Description, known.Supports, seen), append([]string{}, known.Secrets...), known.Config,
		})
	}
	return shown, nil
}
