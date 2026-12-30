package deals

import (
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/contracts/money"
	"aphel/contracts/workflow"
	"aphel/fault"
	"aphel/fields"
	"aphel/native"
	"aphel/payload"
	"aphel/query"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

const mostRead = 1000

func readable(ctx context.Context, wanted *query.Query) (*record.Entity, *fields.Set, *query.Plan, error) {
	if err := access.Require(ctx, crm.ReadDeals); err != nil {
		return nil, nil, nil, err
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, nil, nil, err
	}
	set, err := fields.Visible(ctx, owner)
	if err != nil {
		return nil, nil, nil, err
	}
	plan, err := query.Prepare(ctx, owner, wanted)
	if err != nil {
		return nil, nil, nil, err
	}
	return owner, set, plan, plan.Constrain(ctx)
}

type probabilities struct{}

func (probabilities) read(ctx context.Context, wanted *query.Query) (*fields.Set, *query.Plan, []workflow.PipelineStage, error) {
	_, set, plan, err := readable(ctx, wanted)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := set.Require(amountField, money.BaseField, expectedField); err != nil {
		return nil, nil, nil, err
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	pipelines, err := catalog.Pipelines(ctx, kind)
	if err != nil || len(pipelines) == 0 {
		return set, plan, nil, err
	}
	ids := make([]string, len(pipelines))
	for index := range pipelines {
		ids[index] = pipelines[index].ID
	}
	stages, err := catalog.Stages(ctx, ids...)
	return set, plan, stages, err
}

func (p probabilities) Groups(ctx context.Context, wanted *query.Query, source deals.ProbabilitySource, credited deals.Credited) ([]deals.ProbabilityGroup, error) {
	set, plan, stages, err := p.read(ctx, wanted)
	if err != nil {
		return nil, err
	}
	if set.Hides(probabilityField) {
		source = deals.OfStage
	}
	return probabilityGroups(ctx, plan, stages, source, credited)
}

func (p probabilities) Deals(ctx context.Context, wanted *query.Query, request deals.ProbabilityRequest) ([]deals.ProbabilityDeal, int, error) {
	if request.Page.Size < 1 || request.Page.Size > mostRead {
		return nil, 0, fault.New(fault.Validation, "", "deal probability page limit must be between 1 and 1000")
	}
	set, plan, stages, err := p.read(ctx, wanted)
	if err != nil {
		return nil, 0, err
	}
	if set.Hides(probabilityField) {
		request.Source = deals.OfStage
	}
	found, total, err := probableDeals(ctx, plan, stages, &request)
	for index := range found {
		one := &found[index]
		blank(set, titleField, &one.Title)
		blank(set, currencyField, &one.Currency)
		blank(set, stageField, &one.StageName)
		blank(set, ownerField, &one.OwnerID)
		blank(set, ownerField, &one.OwnerName)
	}
	return found, total, err
}

func blank[T any](set *fields.Set, key string, value *T) {
	if set.Hides(key) {
		*value = *new(T)
	}
}

type credits struct{}

func (credits) WonTotal(ctx context.Context, credited deals.Credited, amount string, from, to time.Time) (deals.CreditTotals, error) {
	owner, set, plan, err := readable(ctx, &query.Query{Limit: 1, Filter: query.And(
		ofStatus(won), *query.Where(closedField, "between", []any{from.Format(time.DateOnly), to.Format(time.DateOnly)}),
	)})
	if err != nil {
		return deals.CreditTotals{}, err
	}
	if err := set.Require(amount); err != nil {
		return deals.CreditTotals{}, err
	}
	column := owner.Field(amount)
	if column == nil {
		return deals.CreditTotals{}, fault.New(fault.Internal, "", "deal field "+amount+" is not a column")
	}
	return creditedTotal(ctx, plan, column.StoredIn(), credited)
}

func (c credits) WonMonths(ctx context.Context, credited deals.Credited, amount string, from, to time.Time) (map[string]deals.CreditTotals, error) {
	months := map[string]deals.CreditTotals{}
	for month := from.AddDate(0, 0, 1-from.Day()); !month.After(to); month = month.AddDate(0, 1, 0) {
		last := month.AddDate(0, 1, -1)
		if last.After(to) {
			last = to
		}
		found, err := c.WonTotal(ctx, credited, amount, month, last)
		if err != nil {
			return nil, err
		}
		months[month.Format(time.DateOnly)] = found
	}
	return months, nil
}

type renewals struct{}

func textOf(day *time.Time) any {
	if day == nil {
		return nil
	}
	return day.Format(time.DateOnly)
}

func (renewals) CreateRenewal(ctx context.Context, creation deals.RenewalCreation) (string, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return "", err
	}
	input := detailed(owner, &records.Input{Values: record.Values{
		titleField: creation.Title, amountField: renewedAmount(creation.Amount), currencyField: creation.Currency, pipelineField: creation.PipelineID, stageField: creation.StageID,
		expectedField: textOf(creation.ExpectedClose), contactField: optional(creation.ContactID), companyField: optional(creation.CompanyID), ownerField: optional(creation.OwnerID),
		sourceField: optional(creation.Source), contractStartField: textOf(creation.ContractStart),
	}, Custom: record.Values{}}, payload.Optional[string]{})
	input.Extra.(*details).renewalOf = &creation.OriginalID
	return records.Create(ctx, owner, input)
}

func renewedAmount(amount *decimal.Decimal) any {
	if amount == nil {
		return nil
	}
	return amount.StringFixed(2)
}

func (renewals) Target(ctx context.Context, id string) (*deals.RenewalTarget, error) {
	return targetOf(ctx, id)
}

func (renewals) Rows(ctx context.Context, wanted *query.Query) ([]deals.RenewalRow, error) {
	if wanted.Limit < 1 || wanted.Limit > mostRead {
		return nil, fault.New(fault.Validation, "", "a bounded deal query is required")
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	ids, _, err := query.List(ctx, owner, wanted)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	set, err := fields.Visible(ctx, owner)
	if err != nil {
		return nil, err
	}
	rows, err := renewalRows(ctx, ids)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	if !set.Hides(stageField) {
		if names, err = stageNames(ctx, rows); err != nil {
			return nil, err
		}
	}
	byID := make(map[string]deals.RenewalRow, len(rows))
	for index := range rows {
		one := &rows[index]
		if one.StageName = names[one.stage]; one.StageName == "" && !set.Hides(stageField) {
			one.StageName = one.stage
		}
		blank(set, titleField, &one.Title)
		blank(set, amountField, &one.Amount)
		blank(set, currencyField, &one.Currency)
		blank(set, contractEndField, &one.ContractEnd)
		blank(set, ownerField, &one.OwnerID)
		blank(set, ownerField, &one.OwnerName)
		byID[one.ID] = one.RenewalRow
	}
	shown := make([]deals.RenewalRow, 0, len(ids))
	for _, id := range ids {
		if one, found := byID[id]; found {
			shown = append(shown, one)
		}
	}
	return shown, nil
}

func stageNames(ctx context.Context, rows []renewalRow) (map[string]string, error) {
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for index := range rows {
		ids[index] = rows[index].stage
	}
	return catalog.StageNames(ctx, ids)
}

func (renewals) Due(ctx context.Context, due deals.RenewalsDue) ([]deals.RenewalCandidate, error) {
	conditions := []query.Filter{
		*query.Where(pipelineField, "eq", due.PipelineID), ofStatus(won), *query.Where(contractEndField, "gte", due.Today.Format(time.DateOnly)),
		*query.Where(contractEndField, "lte", due.Today.AddDate(0, 0, due.DaysBefore).Format(time.DateOnly)),
	}
	if after := due.After; after != nil {
		end := after.ContractEnd.Format(time.DateOnly)
		conditions = append(conditions, *query.Or(
			*query.Where(contractEndField, "gt", end), *query.And(*query.Where(contractEndField, "eq", end), *query.Where("id", "gt", after.ID)),
		))
	}
	items, _, err := records.Rows(ctx, kind, &query.Query{
		Filter: query.And(conditions...), Sort: query.ParseSort(contractEndField + ",id"), Archived: query.WithArchived, Limit: 100,
	})
	if err != nil {
		return nil, err
	}
	found := make([]deals.RenewalCandidate, len(items))
	for index, item := range items {
		end, valid := clock.ParseDay(written(item, contractEndField))
		if !valid {
			return nil, fault.New(fault.Forbidden, "", "deal contract end is not readable")
		}
		found[index] = deals.RenewalCandidate{ID: item["id"].(string), ContractEnd: end.Time}
	}
	return found, nil
}

func (renewals) Existing(ctx context.Context, original string) (*deals.ExistingRenewal, error) {
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	found, err := records.Load(ctx, owner, original)
	if err != nil || found == nil {
		return nil, err
	}
	return renewalOf(ctx, original)
}
