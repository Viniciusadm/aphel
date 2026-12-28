package pending

import (
	"aphel/access"
	"aphel/module"
	"aphel/record"
)

var Modules = []module.Module{
	{
		Key: "kernel", Name: "Kernel", Required: true,
		Permissions: []access.Definition{
			{Permission: "settings.manage", RecordScoped: false},
			{Permission: "users.manage", RecordScoped: false},
			{Permission: "audit.read", RecordScoped: false},
			{Permission: "system.manage", RecordScoped: false},
			{Permission: "records.share", RecordScoped: false},
		},
	},
	{
		Key: "objects", Name: "Objects", Required: false,
	},
	{
		Key: "notifications", Name: "Notifications", Required: false,
	},
	{
		Key: "config_packages", Name: "Configuration packages", Required: false,
	},
	{
		Key: "search", Name: "Search", Required: false,
	},
	{
		Key: "saved_views", Name: "SavedViews", Required: false,
	},
	{
		Key: "record_layouts", Name: "RecordLayouts", Required: false,
	},
	{
		Key: "formulas", Name: "Formulas", Required: false,
	},
	{
		Key: "validation_rules", Name: "ValidationRules", Required: false,
	},
	{
		Key: "people", Name: "People", Required: false,
		Requires: []string{"organizations"},
		Permissions: []access.Definition{
			{Permission: "people.read", RecordScoped: true},
			{Permission: "people.create", RecordScoped: true},
			{Permission: "people.update", RecordScoped: true},
			{Permission: "people.delete", RecordScoped: true},
			{Permission: "people.export", RecordScoped: true},
			{Permission: "people.archive", RecordScoped: true},
		},
		Entities: []*record.Entity{
			{Type: "people.person", Table: "people", OwnerColumn: "owner_id", Traits: []string{"automations.subject", "exports.exportable", "imports.fields", "imports.importable", "messaging.sequenceable", "notifications.subject", "party.contact_points", "privacy.personal_data", "records.relatable", "scoring.subject", "tagging.taggable", "ui.plural_labels", "ui.primary_type", "ui.singular_labels", "ui.web_path", "validation_rules.subject"}, Read: "people.read", Update: "people.update"},
		},
	},
	{
		Key: "organizations", Name: "Organizations", Required: false,
		Permissions: []access.Definition{
			{Permission: "organizations.read", RecordScoped: true},
			{Permission: "organizations.create", RecordScoped: true},
			{Permission: "organizations.update", RecordScoped: true},
			{Permission: "organizations.delete", RecordScoped: true},
			{Permission: "organizations.export", RecordScoped: true},
			{Permission: "organizations.archive", RecordScoped: true},
		},
		Entities: []*record.Entity{
			{Type: "organizations.organization", Table: "organizations", OwnerColumn: "owner_id", Traits: []string{"automations.subject", "exports.exportable", "imports.fields", "imports.importable", "notifications.subject", "party.contact_points", "privacy.personal_data", "records.relatable", "scoring.subject", "tagging.taggable", "ui.plural_labels", "ui.primary_type", "ui.singular_labels", "ui.web_path", "validation_rules.subject"}, Read: "organizations.read", Update: "organizations.update"},
		},
	},
	{
		Key: "leads", Name: "Leads", Required: false,
		Requires: []string{"people", "organizations"},
		Permissions: []access.Definition{
			{Permission: "lifecycle.manage", RecordScoped: false},
		},
	},
	{
		Key: "scoring", Name: "Scoring", Required: false,
		Requires: []string{"people", "organizations"},
		Permissions: []access.Definition{
			{Permission: "scoring.manage", RecordScoped: false},
		},
	},
	{
		Key: "money", Name: "Money", Required: false,
		Permissions: []access.Definition{
			{Permission: "money.read", RecordScoped: false},
		},
	},
	{
		Key: "workflow", Name: "Workflow", Required: false,
		Permissions: []access.Definition{
			{Permission: "workflow.read", RecordScoped: false},
		},
	},
	{
		Key: "deals", Name: "Deals", Required: false,
		Requires: []string{"money", "workflow"},
		Permissions: []access.Definition{
			{Permission: "deals.read", RecordScoped: true},
			{Permission: "deals.create", RecordScoped: true},
			{Permission: "deals.update", RecordScoped: true},
			{Permission: "deals.delete", RecordScoped: true},
			{Permission: "deals.export", RecordScoped: true},
			{Permission: "deals.archive", RecordScoped: true},
		},
		Entities: []*record.Entity{
			{Type: "deals.deal", Table: "deals", OwnerColumn: "owner_id", Partition: &record.Partition{Column: "record_type", Value: "deals.deal"}, Members: &record.Members{Table: "deal_members", RecordColumn: "deal_id", UserColumn: "user_id", RecordKey: "id"}, Traits: []string{"assignment.workload", "automations.subject", "exports.exportable", "imports.fields", "imports.importable", "line_items.attachable", "money.amount", "notifications.subject", "privacy.fields", "privacy.personal_data", "privacy.retention", "records.relatable", "scoring.subject", "tagging.taggable", "ui.plural_labels", "ui.primary_type", "ui.singular_labels", "ui.web_path", "validation_rules.subject", "workflow.staged"}, Read: "deals.read", Update: "deals.update"},
		},
	},
	{
		Key: "line_items", Name: "Line items", Required: false,
		Permissions: []access.Definition{
			{Permission: "line_items.read", RecordScoped: false},
		},
	},
	{
		Key: "deals_revenue", Name: "Deal revenue", Required: false,
		Requires: []string{"deals", "line_items"},
	},
	{
		Key: "renewals", Name: "Renewals", Required: false,
		Requires: []string{"workflow"},
		After:    []string{"deals", "workflow", "line_items"},
	},
	{
		Key: "goals", Name: "Goals", Required: false,
		After: []string{"deals"},
		Permissions: []access.Definition{
			{Permission: "goals.manage", RecordScoped: true},
		},
	},
	{
		Key: "forecast", Name: "Forecast", Required: false,
		Requires: []string{"deals"},
	},
	{
		Key: "tasks", Name: "Tasks", Required: false,
		Permissions: []access.Definition{
			{Permission: "tasks.read", RecordScoped: true},
			{Permission: "tasks.create", RecordScoped: true},
			{Permission: "tasks.update", RecordScoped: true},
			{Permission: "tasks.delete", RecordScoped: true},
			{Permission: "tasks.export", RecordScoped: true},
		},
	},
	{
		Key: "notes", Name: "Notes", Required: false,
		After: []string{"timeline", "search", "followers", "dashboard", "privacy", "automations", "duplicates"},
		Permissions: []access.Definition{
			{Permission: "notes.read", RecordScoped: true},
			{Permission: "notes.create", RecordScoped: true},
			{Permission: "notes.update", RecordScoped: true},
			{Permission: "notes.delete", RecordScoped: true},
		},
	},
	{
		Key: "reminders", Name: "Reminders", Required: false,
		After: []string{"tasks"},
	},
	{
		Key: "timeline", Name: "Timeline", Required: false,
	},
	{
		Key: "favorites", Name: "Favorites", Required: false,
	},
	{
		Key: "followers", Name: "Followers", Required: false,
	},
	{
		Key: "dashboard", Name: "Dashboard", Required: false,
		Permissions: []access.Definition{
			{Permission: "dashboard.manage_boards", RecordScoped: false},
		},
	},
	{
		Key: "reports", Name: "Reports", Required: false,
	},
	{
		Key: "assignment", Name: "Assignment", Required: false,
		Permissions: []access.Definition{
			{Permission: "assignment.manage", RecordScoped: false},
		},
	},
	{
		Key: "segments", Name: "Segments", Required: false,
	},
	{
		Key: "telephony", Name: "Calls", Required: false,
		Requires: []string{"tasks", "people", "saved_views"},
	},
	{
		Key: "whatsapp", Name: "WhatsApp", Required: false,
		Requires: []string{"messaging"},
	},
	{
		Key: "email", Name: "Email", Required: false,
		Permissions: []access.Definition{
			{Permission: "emails.read", RecordScoped: true},
			{Permission: "emails.send", RecordScoped: true},
		},
	},
	{
		Key: "sequences", Name: "Sequences", Required: false,
		After: []string{"email", "people", "tasks"},
		Permissions: []access.Definition{
			{Permission: "sequences.read", RecordScoped: true},
			{Permission: "sequences.enroll", RecordScoped: true},
			{Permission: "sequences.manage", RecordScoped: false},
		},
	},
	{
		Key: "booking", Name: "Booking", Required: false,
		Requires: []string{"tasks", "people"},
		After:    []string{"assignment"},
		Permissions: []access.Definition{
			{Permission: "booking.manage", RecordScoped: true},
		},
	},
	{
		Key: "approvals", Name: "Approvals", Required: false,
		Permissions: []access.Definition{
			{Permission: "approvals.manage", RecordScoped: false},
		},
	},
	{
		Key: "automations", Name: "Automations", Required: false,
		Permissions: []access.Definition{
			{Permission: "automations.manage", RecordScoped: false},
		},
	},
	{
		Key: "webhooks", Name: "Webhooks", Required: false,
	},
	{
		Key: "integrations", Name: "Integrations", Required: false,
	},
	{
		Key: "connectors", Name: "Local connectors", Required: false,
	},
	{
		Key: "document_library", Name: "Document library", Required: false,
		Permissions: []access.Definition{
			{Permission: "document_library.read", RecordScoped: true},
			{Permission: "document_library.upload", RecordScoped: true},
			{Permission: "document_library.manage", RecordScoped: false},
		},
	},
	{
		Key: "customer_portal", Name: "Customer area", Required: false,
		Requires: []string{"site", "people"},
		Permissions: []access.Definition{
			{Permission: "customer_portal.manage", RecordScoped: false},
		},
	},
	{
		Key: "certificates", Name: "Digital certificates", Required: false,
		Permissions: []access.Definition{
			{Permission: "certificates.view", RecordScoped: false},
			{Permission: "certificates.manage", RecordScoped: false},
			{Permission: "certificates.use", RecordScoped: false},
		},
	},
	{
		Key: "finance", Name: "Finance", Required: false,
		Permissions: []access.Definition{
			{Permission: "finance.read", RecordScoped: false},
			{Permission: "finance.manage", RecordScoped: false},
		},
	},
	{
		Key: "wasm_runtime", Name: "WebAssembly runtime", Required: true,
	},
	{
		Key: "imports", Name: "Imports", Required: false,
	},
	{
		Key: "exports", Name: "Exports", Required: false,
	},
	{
		Key: "bulk_actions", Name: "Bulk actions", Required: false,
		After: []string{"exports"},
	},
	{
		Key: "duplicates", Name: "Duplicates", Required: false,
		After: []string{"leads", "trash"},
	},
	{
		Key: "trash", Name: "Trash", Required: false,
	},
	{
		Key: "privacy", Name: "Privacy", Required: false,
		Permissions: []access.Definition{
			{Permission: "privacy.manage", RecordScoped: false},
		},
	},
	{
		Key: "org_export", Name: "Full export", Required: false,
		Permissions: []access.Definition{
			{Permission: "organization.export", RecordScoped: false},
		},
	},
	{
		Key: "catalog_items", Name: "Products", Required: false,
		Permissions: []access.Definition{
			{Permission: "catalog_items.read", RecordScoped: true},
			{Permission: "catalog_items.export", RecordScoped: true},
			{Permission: "catalog_items.create", RecordScoped: true},
			{Permission: "catalog_items.update", RecordScoped: true},
			{Permission: "catalog_items.delete", RecordScoped: true},
		},
	},
	{
		Key: "pricing", Name: "Price lists", Required: false,
		Requires: []string{"catalog_items"},
		After:    []string{"organizations", "segments"},
	},
	{
		Key: "quotes", Name: "Quotes", Required: false,
		Requires: []string{"documents", "workflow", "deals"},
		After:    []string{"pricing"},
		Permissions: []access.Definition{
			{Permission: "quotes.read", RecordScoped: true},
			{Permission: "quotes.create", RecordScoped: true},
			{Permission: "quotes.update", RecordScoped: true},
			{Permission: "quotes.delete", RecordScoped: true},
			{Permission: "quotes.send", RecordScoped: true},
		},
	},
	{
		Key: "proposals", Name: "Proposals", Required: false,
		Requires: []string{"documents", "deals"},
		After:    []string{"quotes"},
		Permissions: []access.Definition{
			{Permission: "proposals.manage", RecordScoped: false},
			{Permission: "proposals.generate", RecordScoped: false},
		},
	},
	{
		Key: "forms", Name: "Lead forms", Required: false,
		Requires: []string{"people"},
		After:    []string{"leads", "deals", "tasks", "assignment"},
		Permissions: []access.Definition{
			{Permission: "forms.manage", RecordScoped: false},
		},
	},
	{
		Key: "ai", Name: "AI", Required: false,
		Permissions: []access.Definition{
			{Permission: "ai.use", RecordScoped: false},
			{Permission: "ai.view_usage", RecordScoped: false},
			{Permission: "ai_fields.review", RecordScoped: false},
			{Permission: "ai_fields.manage", RecordScoped: false},
			{Permission: "ai_agents.use", RecordScoped: false},
			{Permission: "ai_agents.manage", RecordScoped: false},
			{Permission: "ai_knowledge.teach", RecordScoped: false},
		},
	},
	{
		Key: "sso", Name: "Single sign-on (OIDC)", Required: false,
	},
	{
		Key: "google", Name: "Google", Required: false,
		Requires: []string{"sso"},
		Permissions: []access.Definition{
			{Permission: "google.calendar_sync", RecordScoped: true},
		},
	},
	{
		Key: "microsoft", Name: "Microsoft", Required: false,
		Requires: []string{"sso"},
		Permissions: []access.Definition{
			{Permission: "microsoft.calendar_sync", RecordScoped: true},
		},
	},
	{
		Key: "esign", Name: "Electronic signature", Required: false,
		After: []string{"tasks"},
		Permissions: []access.Definition{
			{Permission: "esign.send", RecordScoped: false},
			{Permission: "esign.view", RecordScoped: false},
		},
	},
	{
		Key: "enrichment", Name: "Data enrichment", Required: false,
		After: []string{"deals", "tasks"},
		Permissions: []access.Definition{
			{Permission: "enrichment.use", RecordScoped: false},
		},
	},
	{
		Key: "messaging", Name: "Messaging channels", Required: false,
		Requires: []string{"people"},
		After:    []string{"deals", "tasks", "notifications"},
		Permissions: []access.Definition{
			{Permission: "messaging.view", RecordScoped: true},
			{Permission: "messaging.reply", RecordScoped: true},
			{Permission: "messaging.manage_channels", RecordScoped: false},
		},
	},
	{
		Key: "calendar", Name: "Calendar", Required: false,
		Permissions: []access.Definition{
			{Permission: "calendar.read", RecordScoped: false},
		},
	},
	{
		Key: "business_calendar", Name: "Business calendars", Required: false,
	},
	{
		Key: "service_catalog", Name: "Service catalog", Required: false,
		Permissions: []access.Definition{
			{Permission: "service_catalog.read", RecordScoped: true},
			{Permission: "service_catalog.manage", RecordScoped: false},
		},
	},
	{
		Key: "dependencies", Name: "Dependencies", Required: false,
		Requires: []string{"workflow"},
	},
	{
		Key: "tickets", Name: "Tickets", Required: false,
		Requires: []string{"workflow", "people", "organizations", "service_catalog", "dependencies"},
		After:    []string{"messaging", "sla", "ai", "assignment"},
		Permissions: []access.Definition{
			{Permission: "tickets.read", RecordScoped: true},
			{Permission: "tickets.create", RecordScoped: true},
			{Permission: "tickets.update", RecordScoped: true},
			{Permission: "tickets.delete", RecordScoped: true},
			{Permission: "tickets.triage", RecordScoped: true},
		},
		Entities: []*record.Entity{
			{Type: "tickets.ticket", Table: "tickets", OwnerColumn: "owner_id", TeamColumn: "team_id", Traits: []string{"assignment.workload_open_while_empty", "automations.subject", "exports.exportable", "imports.importable", "notifications.subject", "records.owner_assigned_later", "records.relatable", "records.team_access", "tagging.taggable", "ui.plural_labels", "ui.primary_type", "ui.singular_labels", "ui.web_path", "validation_rules.subject", "workflow.staged"}, Read: "tickets.read", Update: "tickets.update"},
		},
	},
	{
		Key: "sla", Name: "SLA", Required: false,
		Requires: []string{"workflow"},
		After:    []string{"business_calendar"},
	},
	{
		Key: "knowledge", Name: "Knowledge base", Required: false,
		Requires: []string{"publication"},
		After:    []string{"ai", "search"},
		Permissions: []access.Definition{
			{Permission: "knowledge.article.read", RecordScoped: true},
			{Permission: "knowledge.article.create", RecordScoped: true},
			{Permission: "knowledge.article.update", RecordScoped: true},
			{Permission: "knowledge.article.delete", RecordScoped: true},
			{Permission: "knowledge.publish", RecordScoped: false},
		},
	},
	{
		Key: "bots", Name: "Bots", Required: false,
		Requires: []string{"messaging"},
		After:    []string{"ai", "tickets"},
		Permissions: []access.Definition{
			{Permission: "bots.read", RecordScoped: false},
			{Permission: "bots.manage", RecordScoped: false},
		},
	},
	{
		Key: "assistant", Name: "Assistente", Required: false,
		Requires: []string{"ai"},
		Permissions: []access.Definition{
			{Permission: "assistant.use", RecordScoped: false},
			{Permission: "assistant.manage", RecordScoped: false},
		},
	},
	{
		Key: "documents", Name: "Documents", Required: false,
	},
	{
		Key: "site", Name: "Public site", Required: false,
		Requires: []string{"publication"},
		After:    []string{"tagging"},
		Permissions: []access.Definition{
			{Permission: "site.appearance.edit", RecordScoped: false},
			{Permission: "site.design.edit", RecordScoped: false},
			{Permission: "site.page.read", RecordScoped: true},
			{Permission: "site.page.create", RecordScoped: true},
			{Permission: "site.page.update", RecordScoped: true},
			{Permission: "site.page.delete", RecordScoped: true},
			{Permission: "site.page.publish", RecordScoped: false},
			{Permission: "site.customers.read", RecordScoped: true},
			{Permission: "site.customers.invite", RecordScoped: false},
		},
	},
	{
		Key: "publication", Name: "Publication", Required: false,
		After: []string{"approvals"},
	},
	{
		Key: "media", Name: "Media library", Required: false,
		Permissions: []access.Definition{
			{Permission: "media.assets.read", RecordScoped: false},
			{Permission: "media.assets.manage", RecordScoped: false},
		},
	},
}
