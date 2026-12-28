package deals

import (
	"aphel/access"
	"aphel/change"
	"aphel/contracts/configuration"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/merges"
	"aphel/contracts/timeline"
	"aphel/contracts/workflow"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
	"aphel/staged"
)

var Module = module.Module{
	Key:         deals.Key,
	Name:        "Deals",
	Description: "Deals, stage changes, the Kanban board and the team of each deal",
	Requires:    []string{"money", "workflow"},
	Contracts:   []module.Contract{deals.Contract},
	Entities:    []*record.Entity{entity},
	Extends:     []record.Addition{itemTable},
	Tables:      []string{dealsTable, "deal_contacts", "deal_member_roles", "deal_members", "deal_stage_history"},
	Routes:      routes,
	Permissions: []access.Definition{
		{Permission: crm.ReadDeals, RecordScoped: true},
		{Permission: crm.CreateDeals, RecordScoped: true},
		{Permission: crm.UpdateDeals, RecordScoped: true},
		{Permission: crm.DeleteDeals, RecordScoped: true},
		{Permission: crm.ExportDeals, RecordScoped: true},
		{Permission: crm.ArchiveDeals, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
	},
	Consumers:  []outbox.Consumer{activityConsumer, historyConsumer, teamConsumer},
	Public:     publicEvents(),
	Lifecycle:  module.Lifecycle{Enabled: recalculateEverything},
	Extensions: extensions(),
	Migrations: []module.Migration{{Version: 1, Description: "create deals", File: "0001_create_deals.sql"}},
}

func extensions() []any {
	listed := []any{
		settling, purged, pipelineConstraint, loader, projection, recalculation, associations, contextSource, followedSource, stageHistory, dealHistory,
		timeline.EventScope(companyEvents), merges.References(references{}), workflow.Source(staged.Table{Kind: kind}), configuration.Section(section),
		deals.Financials(financials{}), deals.Lifecycle(lifecycle{}), deals.ProbabilityReader(probabilities{}), deals.CreditReader(credits{}),
		deals.RenewalWriter(renewals{}), deals.RenewalReader(renewals{}),
		summarySource, staleSource, salesWidget, stagesWidget, sourcesWidget, noticeSource, noticeTexts,
		stageTrigger, wonTrigger, lostTrigger, rottingTime, rottingPlanner, moveAction,
	}
	for _, more := range [][]any{noticeKinds, operations, movingHooks()} {
		listed = append(listed, more...)
	}
	return listed
}

func publicEvents() []change.PublicEvent {
	resource := change.PublicResource{Key: kind, Schema: "DealResponse", Nested: map[string]string{"company": crm.Company, "contact": crm.Contact}}
	event := func(name, description string, previous *change.Previous) change.PublicEvent {
		return change.PublicEvent{Type: name, Resource: resource, Description: description, Previous: previous}
	}
	field := func(key string) *change.Previous { return &change.Previous{Field: key} }
	return []change.PublicEvent{
		event(deals.Created, "A deal was created", nil),
		event(updatedEvent, "Fields of a deal changed (stage, pipeline and status have their own events)", &change.Previous{Changes: true}),
		event(stageEvent, "A deal moved to another stage", &change.Previous{Field: "stage", From: "from"}),
		event(pipelineEvent, "A deal moved to another pipeline", &change.Previous{Fields: map[string]string{"pipeline": "from", "stage": "from_stage"}}),
		event(amountEvent, "The amount of a deal changed", field(amountField)),
		event(ownerEvent, "The owner of a deal changed", field("owner")),
		event(expectedEvent, "The expected close date of a deal changed", field(expectedField)),
		event(deals.Won, "A deal was won", nil),
		event(deals.Lost, "A deal was lost", nil),
		event(deals.Reopened, "A won or lost deal was reopened", nil),
		{Type: deals.Deleted, Resource: resource, Description: "A deal was moved to the trash", Deleted: true},
		event("deal.archived", "A deal was archived", nil),
		event("deal.unarchived", "A deal was unarchived", nil),
		event(memberAdded, "A user joined the team of a deal (`previous` has `member.user_id`, `member.role` and `member.credit_percent` as null; the team is at `GET /deals/{id}/members`)", &change.Previous{Changes: true}),
		event(memberUpdated, "The role or revenue credit of a member of a deal changed", &change.Previous{Changes: true}),
		event(memberRemoved, "A user left the team of a deal (`previous` has the user, role and credit of the member)", &change.Previous{Changes: true}),
	}
}
