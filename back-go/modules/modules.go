package modules

import (
	"embed"
	"slices"

	"aphel/core"
	"aphel/module"
	"aphel/modules/ai"
	"aphel/modules/approvals"
	"aphel/modules/assignment"
	"aphel/modules/assistant"
	"aphel/modules/automations"
	"aphel/modules/booking"
	"aphel/modules/bots"
	"aphel/modules/bulk_actions"
	"aphel/modules/business_calendar"
	"aphel/modules/calendar"
	"aphel/modules/catalog_items"
	"aphel/modules/certificates"
	"aphel/modules/config_packages"
	"aphel/modules/connectors"
	"aphel/modules/customer_portal"
	"aphel/modules/dashboard"
	"aphel/modules/deals"
	"aphel/modules/deals_revenue"
	"aphel/modules/dependencies"
	"aphel/modules/document_library"
	"aphel/modules/documents"
	"aphel/modules/duplicates"
	"aphel/modules/email"
	"aphel/modules/enrichment"
	"aphel/modules/esign"
	"aphel/modules/exports"
	"aphel/modules/favorites"
	"aphel/modules/finance"
	"aphel/modules/followers"
	"aphel/modules/forecast"
	"aphel/modules/forms"
	"aphel/modules/formulas"
	"aphel/modules/goals"
	"aphel/modules/google"
	"aphel/modules/imports"
	"aphel/modules/integrations"
	"aphel/modules/knowledge"
	"aphel/modules/leads"
	"aphel/modules/line_items"
	"aphel/modules/media"
	"aphel/modules/messaging"
	"aphel/modules/microsoft"
	"aphel/modules/money"
	"aphel/modules/notes"
	"aphel/modules/notifications"
	"aphel/modules/objects"
	"aphel/modules/org_export"
	"aphel/modules/organizations"
	"aphel/modules/pending"
	"aphel/modules/people"
	"aphel/modules/pricing"
	"aphel/modules/privacy"
	"aphel/modules/publication"
	"aphel/modules/quotes"
	"aphel/modules/record_layouts"
	"aphel/modules/reminders"
	"aphel/modules/renewals"
	"aphel/modules/reports"
	"aphel/modules/saved_views"
	"aphel/modules/scoring"
	"aphel/modules/search"
	"aphel/modules/segments"
	"aphel/modules/sequences"
	"aphel/modules/service_catalog"
	"aphel/modules/site"
	"aphel/modules/sla"
	"aphel/modules/sso"
	"aphel/modules/tagging"
	"aphel/modules/tasks"
	"aphel/modules/telephony"
	"aphel/modules/tickets"
	"aphel/modules/timeline"
	"aphel/modules/trash"
	"aphel/modules/validation_rules"
	"aphel/modules/wasm_runtime"
	"aphel/modules/webhooks"
	"aphel/modules/whatsapp"
	"aphel/modules/workflow"
)

//go:embed */migrations/*.sql
var scripts embed.FS

func All() []module.Module {
	declared := append(slices.Clone(pending.Modules), ai.Module, approvals.Module, assignment.Module, assistant.Module, automations.Module, booking.Module, bots.Module, bulk_actions.Module, business_calendar.Module, calendar.Module, catalog_items.Module, certificates.Module, config_packages.Module, connectors.Module, core.Module, customer_portal.Module, dashboard.Module, deals.Module, deals_revenue.Module, dependencies.Module, document_library.Module, documents.Module, duplicates.Module, email.Module, enrichment.Module, esign.Module, exports.Module, favorites.Module, finance.Module, followers.Module, forecast.Module, forms.Module, formulas.Module, goals.Module, google.Module, imports.Module, integrations.Module, knowledge.Module, leads.Module, line_items.Module, media.Module, messaging.Module, microsoft.Module, money.Module, notes.Module, notifications.Module, objects.Module, org_export.Module, organizations.Module, people.Module, pricing.Module, privacy.Module, publication.Module, quotes.Module, record_layouts.Module, reminders.Module, renewals.Module, reports.Module, saved_views.Module, scoring.Module, search.Module, segments.Module, sequences.Module, service_catalog.Module, site.Module, sla.Module, sso.Module, tagging.Module, tasks.Module, telephony.Module, tickets.Module, timeline.Module, trash.Module, validation_rules.Module, wasm_runtime.Module, webhooks.Module, whatsapp.Module, workflow.Module)
	for index := range declared {
		declared[index].Migrations = slices.Clone(declared[index].Migrations)
		for step := range declared[index].Migrations {
			migration := &declared[index].Migrations[step]
			content, err := scripts.ReadFile(declared[index].Key + "/migrations/" + migration.File)
			if err != nil {
				panic(err)
			}
			migration.SQL = string(content)
		}
	}
	return declared
}
