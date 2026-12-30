package customer_portal

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/contracts/portal"
	"aphel/contracts/site"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/record"
)

const (
	canManage access.Permission = "customer_portal.manage"

	bulkJob = "customer_portal.bulk_access"

	eventGranted = "customer_portal.access_granted"
	eventChanged = "customer_portal.access_changed"
	eventRevoked = "customer_portal.access_revoked"
	eventBulk    = "customer_portal.bulk_access_completed"
)

var Module = module.Module{
	Key:         portal.Key,
	Name:        "Customer area",
	Description: "The customer area on the site: people of a client company sign in with their own account, switch between the companies they reach and see the sections modules and plugins contribute (documents, requests, finance, payroll), each limited by the person's role in that company",
	Requires:    []string{site.Key, people.Key},
	Permissions: []access.Definition{{Permission: canManage, Roles: []string{"admin", "manager"}}},
	Tables:      []string{accessTable},
	Migrations:  []module.Migration{{Version: 1, Description: "create customer area access", File: "0001_create_customer_portal.sql"}},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{bulkJob: grantInBackground},
	Lifecycle: module.Lifecycle{
		Purge: purge,
		Export: func(ctx context.Context) (any, error) {
			total, err := countAll(ctx)
			return map[string]any{"accesses_total": total}, err
		},
	},
	Extensions: []any{
		area{},
		site.API(serve),
		&site.Identifier{Labels: identifierLabels, Identify: identify},
		&record.Hooks{
			Priority: module.UsualPriority, Types: []string{people.Record, organizations.Record},
			Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
				return forget(ctx, tx, subject)
			},
		},
		module.Handle(portal.Access, module.Spec{
			Effect:      module.Reads,
			Description: "Check that a person reaches a company in the customer area, for plugin sections serving a signed-in customer: { customer_id (request.customer.id) or person_id, company_id } -> { role, sections: [section keys the role sees], slots: [customer_portal.slot names those sections reserve], person_id }, or 403 customer_portal_no_access",
		}, reached),
	},
}
