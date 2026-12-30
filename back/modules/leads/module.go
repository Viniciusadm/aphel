package leads

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/change"
	contract "aphel/contracts/leads"
	"aphel/contracts/organizations"
	"aphel/contracts/party"
	"aphel/contracts/people"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

var Module = module.Module{
	Key:         contract.Key,
	Name:        "Leads",
	Description: "Lifecycle stages of people and organizations, automatic transitions, the lead inbox (qualify, disqualify, convert) and disqualification reasons",
	Requires:    []string{people.Key, organizations.Key},
	Contracts:   []module.Contract{contract.Contract},
	Tables:      []string{"lead_disqualification_reasons", "lead_disqualifications", "lifecycle_settings", "lifecycle_stage_history", "leads_contact_extension", "leads_company_extension"},
	Extends:     []record.Addition{extended(people.Record), extended(organizations.Record)},
	Routes:      routes,
	Permissions: []access.Definition{{Permission: manage, Roles: []string{"admin"}}},
	Public: []change.PublicEvent{
		{Type: leadQualified, Resource: people.Resource, Description: "A lead was qualified in the lead inbox (the contact moved from `lead` to `qualified`)"},
		{Type: leadDisqualified, Resource: people.Resource, Description: "A lead was disqualified in the lead inbox with a reason"},
		{Type: leadConverted, Resource: people.Resource, Description: "A lead was converted: a deal was created with the contact and the contact moved to the converted stage"},
	},
	Consumers: []outbox.Consumer{{Name: "lifecycle.transitions", Accepts: func(event string) bool { return triggers[event] != "" }, Consume: followDeal}},
	Extensions: slices.Concat(
		[]any{following, section, contract.MergeHistory(mergeHistory{}), contract.Converter(converter{}), party.CaptureDefaults(captured)},
		qualifyingForward, disqualifyingForward, convertingForward, convertedForward, operations,
	),
	Migrations: []module.Migration{{Version: 1, Description: "create leads", File: "0001_create_leads.sql"}},
}

type contactInput struct {
	ID string `json:"contact_id"`
}

type disqualifyInput struct {
	contactInput
	disqualifyRequest
}

type convertInput struct {
	contactInput
	convertRequest
}

var operations = []any{
	module.Handle(module.Operation[contactInput, *outcome]{Key: "leads.qualify"}, module.Spec{Effect: module.Writes, Durable: true, Description: "Qualify a contact in the lead stage: { contact_id } -> { contact_id, lifecycle_stage, deal_id }"},
		func(ctx context.Context, input contactInput) (*outcome, error) { return qualify(ctx, input.ID) }),
	module.Handle(module.Operation[disqualifyInput, *outcome]{Key: "leads.disqualify"}, module.Spec{Effect: module.Writes, Durable: true, Description: "Disqualify an open lead with a reason: { contact_id, reason_id, note? } -> { contact_id, lifecycle_stage, deal_id }"},
		func(ctx context.Context, input disqualifyInput) (*outcome, error) {
			return disqualify(ctx, input.ID, &input.disqualifyRequest)
		}),
	module.Handle(module.Operation[convertInput, *outcome]{Key: "leads.convert"}, module.Spec{Effect: module.Writes, Durable: true, Description: "Convert an open lead into a deal: { contact_id, pipeline_id, stage_id?, title?, amount?, currency? } -> { contact_id, lifecycle_stage, deal_id }"},
		func(ctx context.Context, input convertInput) (*outcome, error) {
			return convert(ctx, input.ID, &input.convertRequest)
		}),
}
