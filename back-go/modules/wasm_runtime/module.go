package wasm_runtime

import (
	"maps"
	"slices"

	"aphel/contracts/automation"
	"aphel/contracts/dashboard"
	"aphel/contracts/notifications"
	"aphel/contracts/privacy"
	"aphel/contracts/provisioning"
	"aphel/contracts/site"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/setup"
	"aphel/outbox"
	"aphel/records"
)

const Key = "wasm_runtime"

func sortedKeys[T any](values map[string]T) []string { return slices.Sorted(maps.Keys(values)) }

var Module = module.Module{
	Key:         Key,
	Name:        "WebAssembly runtime",
	Description: "Runtime plugins: install .aphelplugin packages (WebAssembly backend and web bundle) without rebuilding or restarting Aphel",
	Required:    true,
	Routes: func(r *httpapi.Group) {
		administrationRoutes(r)
		dispatchRoutes(r)
		webRoutes(r)
	},
	Jobs:      handlers,
	Schedules: []jobs.Schedule{{Kind: tickJob, Cron: "0 * * * * *", MaxAttempts: 1}},
	Consumers: []outbox.Consumer{{Name: eventsName, When: hasConsumers, Consume: consume}},
	Extensions: []any{
		runtime{}, dispatcher{}, manager{}, directory{}, siteContent{}, catalog.Policy{}, managedHooks, pluginHooks,
		site.API(siteAPI), module.Takeover(aliased), module.PublicPath("p"), module.PluginContributions(contributions),
		module.Holders(setup.Holders), module.Dependents(setup.Dependents), records.CreationGuard(reservedBy),
		notifications.Definitions(notificationKinds), dashboard.WidgetSource(widgets), privacy.SubjectSource(dataSubjects),
		automation.ActionSource(actions), automation.TriggerSource(triggers),
		&provisioning.Provisioner{Kind: "record", Apply: setup.Records}, &provisioning.Provisioner{Kind: "plugin.settings", Apply: setup.PluginSettings},
		archive, restore,
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create plugins", File: "0001_create_plugins.sql"},
		{Version: 2, Description: "create plugins compiled", File: "0002_create_plugins_compiled.sql"},
		{Version: 3, Description: "populate permission metadata", File: "0003_permission_metadata.sql"},
		{Version: 4, Description: "durable plugin effects", File: "0004_durable_effects.sql"},
		{Version: 5, Description: "external operation query results", File: "0005_external_queries.sql"},
		{Version: 6, Description: "plugin change feed", File: "0006_create_plugins_changes.sql"},
		{Version: 7, Description: "plugin module conflicts", File: "0007_create_plugins_module_conflicts.sql"},
		{Version: 8, Description: "plugin packs", File: "0008_create_plugins_packs.sql"},
		{Version: 9, Description: "plugin pack resources", File: "0009_create_plugins_pack_resources.sql"},
		{Version: 10, Description: "drop plugin change feed", File: "0010_drop_plugins_changes.sql"},
	},
}
