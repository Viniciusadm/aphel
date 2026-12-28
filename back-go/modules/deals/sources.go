package deals

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/crm"
	"aphel/contracts/party"
	"aphel/contracts/timeline"
	"aphel/contracts/webhooks"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fields"
	"aphel/module"
	"aphel/native"
	"aphel/query"
	"aphel/record"
	"aphel/tenant"

	"github.com/google/uuid"
)

const visibleAtOnce = 1000

func partyColumn(recordType string) string {
	return map[string]string{crm.Contact: contactField, crm.Company: companyField}[recordType]
}

func withinPipelines(ctx context.Context, plan *query.Plan) error {
	scope, err := access.From(ctx)
	if err != nil || workflow.SeesEveryPipeline(scope) {
		return err
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return err
	}
	pipelines, err := catalog.Pipelines(ctx, kind)
	if err != nil {
		return err
	}
	allowed, restricted := workflow.Restriction(scope, pipelines)
	if !restricted {
		return nil
	}
	if len(allowed) == 0 {
		allowed = []string{uuid.Nil.String()}
	}
	arguments := make([]any, len(allowed))
	for index, id := range allowed {
		arguments[index] = id
	}
	plan.Filter = append(plan.Filter, query.Matching("{record}.pipeline_id IN ("+database.Marks(len(allowed))+")", arguments...))
	return nil
}

var pipelineConstraint = &query.Constraint{Types: []string{kind}, Listing: withinPipelines, Searching: withinPipelines}

func companyEvents(ctx context.Context, s *database.Statement, subject change.Ref) error {
	if subject.Type != crm.Company {
		return nil
	}
	return timeline.AddEventsOf(ctx, s, kind, companyField, subject.ID)
}

var loader = &webhooks.Loader{Resource: kind, Load: func(ctx context.Context, id string) (any, error) { return visible(ctx, id) }}

var purged = &record.Hooks{
	Priority: module.UsualPriority, Types: []string{crm.Contact},
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return unlinkContact(ctx, tx, subject.ID)
	},
}

var related = &ai.Listing{Section: "deals", Kind: kind, Limit: 10, Keys: []string{titleField, amountField, currencyField, statusField, "stage", expectedField, closedField, "last_activity_at"}}

var contextSource = &ai.ContextSource{
	Key: "deals.related", Applies: func(subject string) bool { return partyColumn(subject) != "" },
	Sections: func(ctx context.Context, request *ai.ContextRequest) ([]ai.Section, error) {
		return related.Sections(ctx, request, partyColumn(request.Type))
	},
}

var associations = &party.Associations{Target: kind, Linked: func(ctx context.Context, partyType string, ids []string) ([]string, error) {
	if partyType != crm.Contact || access.Require(ctx, crm.ReadDeals) != nil {
		return nil, nil
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, owner)
	if err != nil || set.Hides(contactField) {
		return nil, err
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	people, err := registry.Require(crm.Contact)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	known, err := query.Among(ctx, db, people, ids)
	if err != nil || len(known) == 0 {
		return nil, err
	}
	candidates, err := openDealsOf(ctx, known)
	if err != nil {
		return nil, err
	}
	var found []string
	for start := 0; start < len(candidates); start += visibleAtOnce {
		some, err := query.Among(ctx, db, owner, candidates[start:min(start+visibleAtOnce, len(candidates))])
		if err != nil {
			return nil, err
		}
		found = append(found, some...)
	}
	return found, nil
}}

type references struct{}

func (references) Move(ctx context.Context, tx *database.Tx, recordType, from, to string) (map[string]int64, error) {
	return moveReferences(ctx, tx, recordType, from, to)
}
