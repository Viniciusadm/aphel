package core

import (
	"context"

	"aphel/access"
	"aphel/administration"
	"aphel/feed"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

const purgeAnswers = "idempotency.purge"

var Module = module.Module{
	Key:         "kernel",
	Name:        "Kernel",
	Description: "Platform of Aphel: identity, records engine, events, jobs and the module runtime",
	Required:    true,
	Permissions: []access.Definition{
		{Permission: access.SettingsManage},
		{Permission: access.UsersManage},
		{Permission: access.AuditRead},
		{Permission: access.SystemManage},
		{Permission: access.RecordsShare, Roles: []string{access.AdminRole}},
	},
	Routes: func(r *httpapi.Group) {
		administration.Mount(r)
		feed.Mount(r)
	},
	Jobs: map[string]jobs.Handler{
		purgeAnswers:       purgeStoredAnswers,
		feed.Schedule.Kind: feed.Prune,
	},
	Schedules: []jobs.Schedule{{Kind: purgeAnswers, Cron: "0 40 * * * *", MaxAttempts: 1}, feed.Schedule},
	Consumers: []outbox.Consumer{feed.Consumer},
}

func purgeStoredAnswers(ctx context.Context, _ jobs.Reserved) error {
	return jobs.Purge(ctx, "DELETE FROM idempotency_keys WHERE expires_at <= UTC_TIMESTAMP(6) LIMIT ?")
}
