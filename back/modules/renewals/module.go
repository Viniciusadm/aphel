package renewals

import (
	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/contracts/notifications"
	cleanup "aphel/contracts/reference_cleanup"
	"aphel/contracts/workflow"
	"aphel/field"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

var Module = module.Module{
	Key:         "renewals",
	Name:        "Renewals",
	Description: "Automatic renewal of won deals whose contract is ending, configured per pipeline",
	Requires:    []string{"workflow"},
	After:       []string{deals.Key, "workflow", lines.Key},
	Extends:     []record.Addition{{Type: crm.Deal, Fields: []record.Field{record.Lookup("renewal_of_deal_id", field.Localized("Renewal of", "Renovação de"), crm.Deal)}}},
	Tables:      []string{"deal_renewals", "pipeline_renewal_settings"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{scanJob: scanDue},
	Schedules:   []jobs.Schedule{{Kind: scanJob, Cron: "0 15 * * * *", MaxAttempts: 1}},
	Consumers:   []outbox.Consumer{notices},
	Public: []change.PublicEvent{{
		Type: renewalEvent, Resource: deals.Resource,
		Description: "A renewal deal was created for a won deal whose contract is ending (the body is the renewal; `renewal_of_deal_id` points to the original)",
	}},
	Extensions: []any{
		configuration.Section(section), dueWidget, purged, notifications.Definition{Kind: noticeKind, EmailByDefault: true},
		&cleanup.Reference{Kinds: []string{workflow.Pipelines, workflow.Stages}, Removed: forget},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create renewals", File: "0001_create_renewals.sql"}},
}

func routes(r *httpapi.Group) {
	const one, id = "/workflow/{pipeline_id}/renewal", "pipeline_id"
	r.Get("/pipeline-renewals", httpapi.Listing(list))
	r.Get(one, httpapi.Finding(id, get))
	r.Put(one, httpapi.Revising(id, update))
}
