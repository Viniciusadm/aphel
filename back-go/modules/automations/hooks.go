package automations

import (
	"context"

	"aphel/contracts/automation"
	"aphel/database"
	"aphel/module"
	"aphel/tenant"
)

type starting struct {
	*automation.Step
	action string
	config any
	dry    bool
}

var actionRunning = &module.Hook[starting]{
	Key: "automation.action_running", Kind: module.Veto,
	Description: "Before an automation action runs (dry run and execution; an error skips it) and, as a filter, the result recorded for the step",
}

func actionHook() module.HookInfo {
	info := actionRunning.Info()
	info.Uses = []module.HookKind{module.Veto, module.Filter}
	return info
}

func (s *starting) values() any {
	return map[string]any{
		"automation_id": s.AutomationID, "run_id": s.RunID, "step_id": s.ID, "action": s.action,
		"record": map[string]any{"record_type": s.Record.Type, "record_id": s.Record.ID}, "config": s.config, "dry_run": s.dry,
	}
}

func forwardedAction() []any {
	return actionRunning.Forward(module.Forwarding[starting]{
		Hook: module.PluginHook{
			Key: actionRunning.Key, RecordType: "*", Kind: module.Veto,
			Description: "Before an automation action runs on a record (dry run and execution), for the record's type; values: { automation_id, run_id, step_id, action, record: { record_type, record_id }, config, dry_run }. An error skips the action",
		},
		RecordID:   func(s *starting) string { return s.Record.ID },
		RecordType: func(s *starting) string { return s.Record.Type },
		Values:     func(s *starting) any { return s.values() },
	})
}

func watched(ctx context.Context, recordType string) (bool, error) {
	runtimes, err := module.Extensions[module.PluginHooks](ctx)
	if err != nil {
		return false, err
	}
	for _, runtime := range runtimes {
		if subscribed, err := runtime.Subscribed(ctx, actionRunning.Key, recordType); err != nil || subscribed {
			return subscribed, err
		}
	}
	return false, nil
}

func beforeAction(ctx context.Context, action *starting) error {
	if found, err := watched(ctx, action.Record.Type); err != nil || !found {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return actionRunning.Run(ctx, tx, action) })
}
