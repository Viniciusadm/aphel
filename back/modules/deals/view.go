package deals

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/money"
	"aphel/contracts/workflow"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

type surroundings struct {
	stages  map[string]*workflow.PipelineStage
	reasons map[string]string
	labels  map[string]map[string]records.Label
	now     time.Time
}

func show(ctx context.Context, shown *record.Entity, ids []string) ([]record.Values, error) {
	items, found, err := records.DetailsBeside(ctx, shown, ids)
	if err != nil || len(items) == 0 {
		return items, err
	}
	around, err := lookAround(ctx, items)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		around.complete(item, stateIn(found[item["id"].(string)]))
	}
	return items, records.Show(ctx, shown, items)
}

func distinct(items []record.Values, key string) (found []string) {
	seen := map[string]bool{}
	for _, item := range items {
		if value, _ := item[key].(string); value != "" && !seen[value] {
			seen[value], found = true, append(found, value)
		}
	}
	return found
}

func lookAround(ctx context.Context, items []record.Values) (*surroundings, error) {
	around := &surroundings{stages: map[string]*workflow.PipelineStage{}, reasons: map[string]string{}, labels: map[string]map[string]records.Label{}, now: clock.Now()}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return nil, err
	}
	stages, err := catalog.Stages(ctx, distinct(items, pipelineField)...)
	if err != nil {
		return nil, err
	}
	for index := range stages {
		around.stages[stages[index].ID] = &stages[index]
	}
	if len(distinct(items, reasonField)) > 0 {
		reasons, err := catalog.LostReasons(ctx)
		if err != nil {
			return nil, err
		}
		for _, reason := range reasons {
			around.reasons[reason.ID] = reason.Name
		}
	}
	for key, party := range map[string]string{contactField: crm.Contact, companyField: crm.Company} {
		if linked := distinct(items, key); len(linked) > 0 {
			if around.labels[key], err = records.Labels(ctx, party, linked); err != nil {
				return nil, err
			}
		}
	}
	return around, nil
}

func moneyText(number *decimal.Decimal) any {
	if number == nil {
		return nil
	}
	return number.StringFixed(2)
}

func (a *surroundings) complete(item record.Values, known state) {
	for key, number := range known.figures() {
		item[key] = moneyText(number)
	}
	item[money.RateField] = nil
	if known.ExchangeRate != nil {
		item[money.RateField] = known.ExchangeRate.String()
	}
	item[noteField], item[renewalField] = optional(known.note), optional(known.RenewalOf)
	a.place(item, known.enteredAt)
	item["contact"], item["company"] = a.named(item, contactField), a.named(item, companyField)
	item["lost_reason"] = nil
	if reason := written(item, reasonField); a.reasons[reason] != "" {
		item["lost_reason"] = map[string]any{"id": reason, "name": a.reasons[reason]}
	}
}

func (a *surroundings) place(item record.Values, entered time.Time) {
	stage, id := a.stages[written(item, stageField)], written(item, stageField)
	if stage == nil {
		stage = &workflow.PipelineStage{ID: id, Name: id, Kind: kindOf(written(item, statusField))}
	}
	item["stage"] = map[string]any{"id": stage.ID, "name": stage.Name, "kind": stage.Kind, "probability": stage.Probability, "rotting_days": stage.RottingDays}
	rotting := workflow.RottingOf(item[statusField] == open, entered, stage.RottingDays, a.now)
	item[workflow.DaysInStageField], item[workflow.IsRottingField], item[workflow.RottingAtField] = rotting.DaysInStage, rotting.IsRotting, instant(rotting.RottingAt)
}

func (a *surroundings) named(item record.Values, key string) any {
	id := written(item, key)
	label, visible := a.labels[key][id]
	if !visible {
		return nil
	}
	shown := map[string]any{"id": id, "name": id}
	if label.Title != nil {
		shown["name"] = *label.Title
	}
	if label.Code != nil {
		shown["code"] = *label.Code
	}
	return shown
}
