package connectors

import (
	"context"

	"aphel/clock"
	"aphel/contracts/connectors"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
)

const purgeJob = "connectors.purge"

var Module = module.Module{
	Key:         connectors.Key,
	Name:        "Local connectors",
	Description: "Agents installed on the organization's own computers: watched folders whose files go to the modules and plugins that receive them, and queries on local data sources (such as an on-premises ERP database) that plugins ask for",
	Tables:      []string{connectorsTable, foldersTable, filesTable, requestsTable},
	Migrations: []module.Migration{
		{Version: 1, Description: "create local connectors", File: "0001_create_connectors.sql"},
		{Version: 2, Description: "file what agents read into folders", File: "0002_folder_filing.sql"},
	},
	Routes:    routes,
	Jobs:      map[string]jobs.Handler{purgeJob: purge},
	Schedules: []jobs.Schedule{{Kind: purgeJob, Cron: "0 30 4 * * *", MaxAttempts: 1}},
	Extensions: []any{
		files.Reference{Table: filesTable, Column: "file_id"},
		module.Handle(connectors.Query, module.Spec{
			Description: "Run a query that a module or plugin declared on a local data source through a connected agent, and wait for its rows: { source, query, params?, connector_id?, timeout_seconds? } -> { rows }. Fails with connector_offline when no online agent has the source configured, connector_query_timeout after the wait (8 s by default, up to 60 s; a plugin route or hook has its own call time, so keep it shorter there) and connector_query_failed when the source answers an error",
			Effect:      module.Reads,
		}, runQuery),
	},
}

func purge(ctx context.Context, _ jobs.Reserved) error {
	now := clock.Now()
	return forgetBefore(ctx, now.Add(-keptFiles), now.Add(-keptRequests))
}
