package automations

import (
	"aphel/access"
	"aphel/contracts/automation"
	"aphel/contracts/configuration"
	"aphel/contracts/notifications"
	"aphel/contracts/timeline"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/system"
)

var Module = module.Module{
	Key:         "automations",
	Name:        "Automations",
	Description: "No-code automations: triggers, conditions and actions over records, versions, dry runs, time triggers, waits and run history",
	Permissions: []access.Definition{{Permission: automation.Manage, Roles: []string{"admin"}}},
	Routes:      routes,
	Tables:      []string{"automation_run_steps", "automation_runs", "automation_time_cursors", "automation_versions", "automations"},
	Hooks:       []module.HookInfo{actionHook()},
	Jobs:        map[string]jobs.Handler{runKind: process, sweepKind: sweep, resumeKind: resume},
	Schedules: []jobs.Schedule{
		{Kind: sweepKind, Cron: "0 * * * * *", MaxAttempts: 1},
		{Kind: resumeKind, Cron: "30 * * * * *", MaxAttempts: 1},
	},
	Consumers: []outbox.Consumer{
		{Name: "automations.trigger", When: wanted, Consume: react},
		{Name: "automations.cancel_waiting", When: deletesSubject, Consume: cancelOfDeleted},
		{Name: "automations.time_catch_up", When: catchesUp, Consume: catchUpWith},
	},
	Extensions: append(append([]any{
		notifications.Definition{Kind: notifications.AutomationMessage, Channels: []notifications.Channel{notifications.InApp, notifications.Push}},
		notifications.Definition{Kind: notifications.AutomationEmail, Channels: []notifications.Channel{notifications.Email}, EmailByDefault: true},
		notifications.Definition{Kind: notifications.AutomationSkipped, Channels: notifications.Channels, EmailByDefault: true},
		&timeline.EventExtension{Enrich: nameActors},
		&configuration.FragmentLayout{Section: section, Collections: []configuration.FragmentCollection{{Kind: itemKind, Fields: []string{"key"}}}},
		system.FailureSource(failures),
		configuration.Section(portableAutomations{}),
		updateFields, assignOwner, sendNotification, sendEmail, createRelated,
		automation.ActionSource(operationActions),
	}, ownTriggers...), forwardedAction()...),
	Migrations: []module.Migration{{Version: 1, Description: "create automations", File: "0001_create_automations.sql"}},
}
