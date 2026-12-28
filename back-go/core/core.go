package core

import (
	"context"

	"aphel/access"
	"aphel/administration"
	"aphel/audit"
	"aphel/catalog"
	"aphel/change"
	"aphel/database"
	"aphel/entities"
	"aphel/feed"
	"aphel/fields"
	fieldsettings "aphel/fields/settings"
	"aphel/files"
	"aphel/httpapi"
	"aphel/identity"
	"aphel/jobs"
	"aphel/modadmin"
	"aphel/module"
	"aphel/objects"
	"aphel/organization/settings"
	"aphel/outbox"
	"aphel/permissions"
	"aphel/preferences"
	"aphel/records"
	"aphel/sharing"
	"aphel/system"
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
	Public: []change.PublicEvent{{
		Type:        settings.EventProfile,
		Resource:    change.PublicResource{Key: "organization", Payload: true},
		Description: settings.ProfileDescription,
		Previous:    &change.Previous{Fields: map[string]string{"currency": "previous_currency"}},
	}},
	Routes: func(r *httpapi.Group) {
		administration.Mount(r)
		audit.Mount(r)
		feed.Mount(r)
		settings.Mount(r)
		preferences.Mount(r)
		files.Mount(r)
		fieldsettings.Mount(r)
		objects.Mount(r)
		entities.Mount(r)
		sharing.Mount(r)
		modadmin.Mount(r)
		system.Mount(r)
		catalog.Mount(r)
	},
	Jobs: map[string]jobs.Handler{
		purgeAnswers:       purgeStoredAnswers,
		feed.Schedule.Kind: feed.Prune,
		identity.NoticeJob: identity.SendNotice,
	},
	Schedules:  []jobs.Schedule{{Kind: purgeAnswers, Cron: "0 40 * * * *", MaxAttempts: 1}, feed.Schedule},
	Extensions: []any{module.PermissionSource(objects.Permissions), module.PermissionSource(permissions.Active), module.RecordSource(objects.Register), objects.Hooks, module.Seed(seedFields), records.FileCleaner(files.DeleteUnreferenced)},
	Consumers:  []outbox.Consumer{feed.Consumer},
}

func purgeStoredAnswers(ctx context.Context, _ jobs.Reserved) error {
	return jobs.Purge(ctx, "DELETE FROM idempotency_keys WHERE expires_at <= UTC_TIMESTAMP(6) LIMIT ?")
}

func seedFields(ctx context.Context, tx *database.Tx, app *module.App) error {
	var keys []string
	for _, declared := range app.Modules() {
		keys = append(keys, declared.Key)
	}
	return fields.Seed(ctx, tx, app.Records().All(), keys)
}
