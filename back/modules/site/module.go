package site

import (
	"aphel/access"
	"aphel/contracts/privacy"
	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/contracts/tagging"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

func managers() []string { return []string{"admin", "manager"} }

func declares(entity string, permission access.Permission) publication.Declaration {
	return publication.Declaration{Entity: entity, Permission: string(permission)}
}

func validating(kind string, priority int, check record.WriteHook) *record.Hooks {
	return &record.Hooks{Priority: priority, Types: []string{kind}, Validating: check}
}

var Module = module.Module{
	Key:         site.Key,
	Name:        "Public site",
	Description: "Public pages that plugins declare (blog posts, catalogs, landing pages), rendered on the server from their published records",
	Requires:    []string{publication.Key},
	After:       []string{tagging.Key},
	Contracts:   []module.Contract{site.Contract},
	Permissions: []access.Definition{
		{Permission: canStyle, Roles: []string{"admin"}}, {Permission: canDesign, Roles: []string{"admin"}},
		{Permission: canReadPages, RecordScoped: true, Roles: managers()},
		{Permission: "site.page.create", RecordScoped: true, Roles: managers()},
		{Permission: "site.page.update", RecordScoped: true, Roles: managers()},
		{Permission: "site.page.delete", RecordScoped: true, Roles: managers()},
		{Permission: canPublishPages, Roles: managers()},
		{Permission: canReadCustomers, RecordScoped: true, Roles: managers()},
		{Permission: canInvite, Roles: []string{"admin"}},
	},
	Entities: []*record.Entity{appearanceEntity(), designEntity(), pageDefinition(), customerEntity()},
	Tables: []string{
		invalidationsTable, redirectsTable, customersTable, sessionsTable, tokensTable, pathsTable, previewsTable, lockTable,
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create site cache invalidations", File: "0001_create_site_cache_invalidations.sql"},
		{Version: 2, Description: "create site redirects", File: "0002_create_site_redirects.sql"},
		{Version: 3, Description: "create site customers", File: "0003_create_site_customers.sql"},
		{Version: 4, Description: "create site path redirects", File: "0004_create_site_path_redirects.sql"},
		{Version: 5, Description: "create site previews", File: "0005_create_site_previews.sql"},
		{Version: 6, Description: "add site customer person", File: "0006_add_site_customer_person.sql"},
		{Version: 7, Description: "add site preview record", File: "0007_add_site_preview_record.sql"},
		{Version: 8, Description: "create site path lock", File: "0008_create_site_path_lock.sql"},
	},
	Routes:    routes,
	Consumers: []outbox.Consumer{invalidator},
	Extensions: []any{
		publicSite{}, configuration{}, ownPages{}, personMerges{}, invalidating, privacy.SubjectSource(subjectCustomers),
		declares(site.AppearanceEntity, canStyle), declares(site.DesignEntity, canDesign), declares(pageEntity, canPublishPages),
		appearanceSeeds, linkSeeds, homeSeeds, redirectSeeds,
		validating(site.AppearanceEntity, 20, checkAppearance), validating(site.DesignEntity, 21, checkDesign),
		&record.Hooks{Priority: 30, Types: []string{pageEntity}, Saving: savingPage}, &record.Hooks{Priority: 30, Validating: guardPaths},
		module.Handle(site.InviteCustomer, module.Spec{Effect: module.Writes, Description: inviteSummary}, invite),
	},
}
