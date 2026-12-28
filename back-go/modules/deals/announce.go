package deals

import (
	"context"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/deals"
	"aphel/contracts/money"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/field"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

const (
	updatedEvent  = "deal.updated"
	deletedEvent  = deals.Deleted
	stageEvent    = "deal.stage_changed"
	pipelineEvent = "deal.pipeline_changed"
	amountEvent   = "deal.amount_changed"
	ownerEvent    = "deal.owner_changed"
	expectedEvent = "deal.expected_close_date_changed"
)

var stageFields = []string{pipelineField, stageField, statusField, closedField, reasonField, noteField, "archived_at"}

type event struct {
	kind    string
	payload map[string]any
}

func numberJSON(number *decimal.Decimal) any {
	if number == nil {
		return nil
	}
	return field.DecimalJSON(*number)
}

func auditNote(_ context.Context, _ *database.Tx, write *record.Write) error {
	if note := stateIn(write.Extra).note; note != nil {
		write.Changes = append(write.Changes, change.Field{Field: noteField, Old: *note})
		slices.SortFunc(write.Changes, func(left, right change.Field) int { return strings.Compare(left.Field, right.Field) })
	}
	return nil
}

func payloadOf(verb string, write *record.Write) any {
	if verb == "created" || verb == "updated" {
		return nil
	}
	return map[string]any{titleField: write.Values[titleField]}
}

type announcement struct {
	*details
	write   *record.Write
	covered []string
	events  []event
}

func announce(ctx context.Context, tx *database.Tx, write *record.Write) error {
	a := &announcement{details: write.Extra.(*details), write: write}
	action, err := a.compose(ctx)
	if err != nil {
		return err
	}
	mutation := change.Mutation{Record: &write.Record, Changes: write.Changes}
	for _, known := range a.events {
		mutation.Type, mutation.Payload = known.kind, known.payload
		if err := change.Publish(ctx, tx, mutation); err != nil {
			return err
		}
	}
	mutation.Type = action
	return change.Audit(ctx, tx, mutation)
}

func (a *announcement) compose(ctx context.Context) (action string, err error) {
	if a.write.Mode == record.Creating {
		a.add(deals.Created, map[string]any{
			titleField: a.write.Values[titleField], amountField: numberJSON(a.after.amount), currencyField: a.write.Values[currencyField], "stage": a.chosen.stage.Ref(),
		})
		a.closing()
		return deals.Created, nil
	}
	if !a.transition {
		if err := a.fields(ctx); err != nil {
			return "", err
		}
		a.moved()
		return updatedEvent, a.pipelines(ctx)
	}
	a.moved()
	if err := a.pipelines(ctx); err != nil {
		return "", err
	}
	if revenue := a.touching([]string{recurringField, annualField, contractField, contractStartField, contractEndField}); len(revenue) > 0 {
		a.add(updatedEvent, map[string]any{"changes": revenue})
	}
	if len(a.events) == 0 {
		a.add(updatedEvent, map[string]any{"changes": a.write.Changes})
	}
	switch {
	case a.statusChanged:
		return map[any]string{won: deals.Won, lost: deals.Lost, open: deals.Reopened}[a.write.Values[statusField]], nil
	case a.stageChanged:
		return stageEvent, nil
	}
	return updatedEvent, nil
}

func (a *announcement) add(kind string, payload map[string]any) {
	a.events = append(a.events, event{kind, payload})
}

func (a *announcement) touching(keys []string) []change.Field {
	found := []change.Field{}
	for _, changed := range a.write.Changes {
		if slices.Contains(keys, changed.Field) {
			found = append(found, changed)
		}
	}
	return found
}

func (a *announcement) specific(kind string, payload map[string]any, keys ...string) {
	payload["changes"] = a.touching(keys)
	a.covered = append(a.covered, keys...)
	a.add(kind, payload)
}

func (a *announcement) fields(ctx context.Context) error {
	if values := a.write.Values; !equal(a.before.amount, a.after.amount) || a.old[currencyField] != values[currencyField] {
		a.specific(amountEvent, map[string]any{"old": numberJSON(a.before.amount), "new": numberJSON(a.after.amount), "currency": values[currencyField]},
			amountField, currencyField, money.BaseField, money.RateField)
	}
	if before, after := written(a.old, ownerField), written(a.write.Values, ownerField); before != after {
		names, err := ownerNames(ctx, before, after)
		if err != nil {
			return err
		}
		a.specific(ownerEvent, map[string]any{"old": names.shown(before, true), "new": names.shown(after, false)}, ownerField)
	}
	if before, after := a.old[expectedField], a.write.Values[expectedField]; before != after {
		a.specific(expectedEvent, map[string]any{"old": before, "new": after}, expectedField)
	}
	general := []change.Field{}
	for _, changed := range a.write.Changes {
		if !slices.Contains(stageFields, changed.Field) && !slices.Contains(a.covered, changed.Field) {
			general = append(general, changed)
		}
	}
	if len(general) > 0 {
		a.events = slices.Insert(a.events, 0, event{updatedEvent, map[string]any{"changes": general}})
	}
	return nil
}

func (a *announcement) moved() {
	if a.chosen == nil {
		return
	}
	if a.stageChanged {
		a.add(stageEvent, map[string]any{"from": a.from.Ref(), "to": a.chosen.stage.Ref(), "stage_entered_at": clock.Text(a.after.enteredAt)})
	}
	state := a.write.Values[statusField]
	explained := state == lost && (a.old[reasonField] != a.write.Values[reasonField] || optional(a.before.note) != optional(a.after.note))
	if !a.statusChanged && !explained {
		return
	}
	if state == open {
		a.add(deals.Reopened, map[string]any{"stage": a.chosen.stage.Ref()})
		return
	}
	a.closing()
}

func (a *announcement) closing() {
	closedAt := a.after.closedAt
	if closedAt == nil {
		closedAt = &a.now
	}
	switch a.write.Values[statusField] {
	case won:
		a.add(deals.Won, map[string]any{amountField: numberJSON(a.after.amount), currencyField: a.write.Values[currencyField], closedField: clock.Text(*closedAt)})
	case lost:
		var reason any
		if a.chosen.reason != nil {
			reason = reasonRef(a.chosen.reason)
		}
		a.add(deals.Lost, map[string]any{"lost_reason": reason, "note": a.after.note, closedField: clock.Text(*closedAt)})
	}
}

func (a *announcement) pipelines(ctx context.Context) error {
	if a.old[pipelineField] == a.write.Values[pipelineField] {
		return nil
	}
	catalog, err := workflow.CatalogOf(ctx)
	if err != nil {
		return err
	}
	from, err := pipelineRef(ctx, catalog, written(a.old, pipelineField))
	if err != nil {
		return err
	}
	to, err := pipelineRef(ctx, catalog, written(a.write.Values, pipelineField))
	if err != nil {
		return err
	}
	a.add(pipelineEvent, map[string]any{"from": from, "to": to, "from_stage": a.from.Ref(), "to_stage": a.chosen.stage.Ref()})
	return nil
}

func pipelineRef(ctx context.Context, catalog workflow.Catalog, id string) (any, error) {
	pipeline, err := catalog.Pipeline(ctx, id)
	if err != nil || pipeline == nil {
		return nil, err
	}
	return pipeline.Ref(), nil
}

func changesPayload(changes []change.Field, source string) map[string]any {
	content := records.ChangesPayload(changes).(map[string]any)
	content["source"] = source
	return content
}
