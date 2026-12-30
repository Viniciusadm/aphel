package publication

import (
	"slices"

	"aphel/contracts/approvals"
	"aphel/contracts/publication"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

var Module = module.Module{
	Key:         publication.Key,
	Name:        "Publication",
	Description: "Immutable revisions of publishable records, immediate and scheduled publication with approval policies, withdrawal and retention",
	After:       []string{approvalsModule},
	Contracts:   []module.Contract{publication.Contract},
	Tables:      []string{requestsTable, filesTable, revisionsTable, subjectsTable},
	Migrations:  []module.Migration{{Version: 1, Description: "create publication", File: "0001_create_publication.sql"}},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{activateJob: activateLater, collectJob: collect},
	Schedules:   []jobs.Schedule{{Kind: collectJob, Cron: "0 30 3 * * *", MaxAttempts: 1}},
	Consumers: []outbox.Consumer{{
		Name: approvalsConsumer, Consume: consumeApproval,
		Accepts: func(event string) bool {
			return slices.Contains([]string{approvals.EventApproved, approvals.EventRejected, approvals.EventCancelled}, event)
		},
	}},
	Extensions: append(operations, approvals.MomentSource(moments), files.Reference{Table: filesTable, Column: "file_id"}, publisher{}),
}
