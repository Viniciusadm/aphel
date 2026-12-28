package leads

import (
	"context"
	"log/slog"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/deals"
	"aphel/contracts/organizations"
	"aphel/contracts/people"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
	"aphel/records"
)

var triggers = map[string]Trigger{
	deals.Created: dealCreated, deals.Reopened: dealCreated, deals.Won: dealWon, deals.Lost: allDealsLost, deals.Deleted: allDealsLost,
}

func followDeal(ctx context.Context, event change.Event) error {
	trigger, known := triggers[event.Type]
	if !known || event.Record == nil || event.Record.Type != deals.RecordType {
		return nil
	}
	ctx = access.With(ctx, access.System())
	settings, err := readSettings(ctx)
	if err != nil {
		return err
	}
	rule := settings.rule(trigger)
	if !rule.Enabled {
		return nil
	}
	lifecycle, found, err := module.Provider[deals.Lifecycle](ctx)
	if err != nil || !found {
		return err
	}
	parties, err := lifecycle.Parties(ctx, event.Record.ID)
	if err != nil || parties == nil {
		return err
	}
	for _, party := range []struct {
		kind string
		id   *string
	}{{people.Record, parties.ContactID}, {organizations.Record, parties.CompanyID}} {
		if party.id == nil {
			continue
		}
		if err := rule.apply(ctx, lifecycle, change.Ref{Type: party.kind, ID: *party.id}); err != nil {
			return err
		}
	}
	return nil
}

func (r *Rule) apply(ctx context.Context, lifecycle deals.Lifecycle, subject change.Ref) error {
	if r.Trigger == allDealsLost {
		outcomes, err := lifecycle.Outcomes(ctx, subject.Type, subject.ID)
		if err != nil || outcomes.Open > 0 || outcomes.Won > 0 || outcomes.Lost == 0 {
			return err
		}
	}
	entity, enabled, err := module.EnabledEntity(ctx, subject.Type)
	if err != nil || !enabled {
		return err
	}
	current, found, err := currentStage(ctx, entity, subject.ID)
	if err != nil || !found || !r.appliesFrom(current) {
		return err
	}
	err = records.Update(ctx, entity, subject.ID, &records.Input{Values: record.Values{stageField: r.Target}, Custom: record.Values{}})
	if err != nil && refused(err) {
		slog.WarnContext(ctx, "lifecycle transition skipped", "record_type", subject.Type, "record_id", subject.ID, "target", r.Target, "error", err)
		return nil
	}
	return err
}

func refused(err error) bool {
	switch fault.From(err).Kind {
	case fault.Validation, fault.NotFound, fault.Conflict, fault.Forbidden:
		return true
	}
	return false
}
