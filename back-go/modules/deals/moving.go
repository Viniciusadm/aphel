package deals

import (
	"context"
	"time"

	"aphel/clock"
	"aphel/contracts/deals"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/module"
	"aphel/record"

	"github.com/shopspring/decimal"
)

type Deal struct {
	ID     string
	Values record.Values
	state  state
}

type StageChange struct {
	Deal     *Deal
	Previous *Deal
	From     *workflow.PipelineStage
	To       *workflow.PipelineStage
}

type Closing struct {
	Deal     *Deal
	Previous *Deal
	Stage    *workflow.PipelineStage
	Reason   *workflow.Reason
}

var (
	stageChanging = &module.Hook[StageChange]{Key: "deal.stage_changing", Args: "StageChange", Kind: module.Veto, Description: "Before a deal moves to another stage; an error blocks the move"}
	winning       = &module.Hook[Closing]{Key: "deal.winning", Args: "ClosingDeal", Kind: module.Veto, Description: "Before a deal is marked as won; an error blocks it"}
	losing        = &module.Hook[Closing]{Key: "deal.losing", Args: "ClosingDeal", Kind: module.Veto, Description: "Before a deal is marked as lost; an error blocks it"}
	wasWon        = &module.Hook[Closing]{Key: deals.Won, Args: "ClosingDeal", Kind: module.Action, Description: "After a deal was won, inside the same transaction"}
	wasLost       = &module.Hook[Closing]{Key: deals.Lost, Args: "ClosingDeal", Kind: module.Action, Description: "After a deal was lost, inside the same transaction"}
)

func pluginHook(key string, usage module.HookKind, description string) module.PluginHook {
	return module.PluginHook{Key: key, RecordType: kind, Kind: usage, Description: description}
}

var stageForPlugins = stageChanging.Forward(module.Forwarding[StageChange]{
	Hook:     pluginHook(stageChanging.Key, module.Veto, "Before a deal moves to another stage; values: { deal, previous, from, to }. An error blocks the move"),
	RecordID: func(moving *StageChange) string { return moving.Deal.ID },
	Values: func(moving *StageChange) any {
		var from any
		if moving.From != nil {
			from = map[string]any{"id": moving.From.ID, "name": moving.From.Name, "kind": moving.From.Kind}
		}
		return map[string]any{"deal": moving.Deal.shown(), "previous": moving.Previous.shown(), "from": from, "to": stageShown(moving.To)}
	},
})

func closingForPlugins(hook *module.Hook[Closing], description string) []any {
	return hook.Forward(module.Forwarding[Closing]{
		Hook:     pluginHook(hook.Key, hook.Kind, description),
		RecordID: func(closing *Closing) string { return closing.Deal.ID },
		Values: func(closing *Closing) any {
			var reason any
			if closing.Reason != nil {
				reason = reasonRef(closing.Reason)
			}
			return map[string]any{"deal": closing.Deal.shown(), "previous": closing.Previous.shown(), "stage": stageShown(closing.Stage), "lost_reason": reason}
		},
	})
}

func movingHooks() []any {
	declared := append([]any{stageChanging, winning, losing, wasWon, wasLost}, stageForPlugins...)
	for _, forwarded := range []struct {
		hook        *module.Hook[Closing]
		description string
	}{
		{winning, "Before a deal is won; values: { deal, previous, stage, lost_reason }. An error blocks it"},
		{losing, "Before a deal is lost; values: { deal, previous, stage, lost_reason }. An error blocks it"},
		{wasWon, "After a deal is won, inside the transaction; values: { deal, previous, stage }"},
		{wasLost, "After a deal is lost, inside the transaction; values: { deal, previous, stage, lost_reason }"},
	} {
		declared = append(declared, closingForPlugins(forwarded.hook, forwarded.description)...)
	}
	return declared
}

func reasonRef(reason *workflow.Reason) workflow.Ref {
	return workflow.Ref{ID: reason.ID, Name: reason.Name}
}

func stageShown(stage *workflow.PipelineStage) any {
	return map[string]any{"id": stage.ID, "pipeline_id": stage.PipelineID, "name": stage.Name, "kind": stage.Kind, "probability": stage.Probability}
}

func decimalText(number *decimal.Decimal) any {
	if number == nil {
		return nil
	}
	return number.StringFixed(max(-number.Exponent(), 0))
}

func (d *Deal) shown() any {
	if d == nil {
		return nil
	}
	view := map[string]any{
		"id": d.ID, amountField: decimalText(d.state.amount), "amount_base": decimalText(d.state.AmountBase), noteField: d.state.note,
		closedField: clock.OptionalExact(d.state.closedAt), enteredField: clock.ExactAt(d.state.enteredAt),
		"created_at": clock.ExactAt(d.state.createdAt), "updated_at": clock.ExactAt(d.state.updatedAt),
	}
	for _, key := range []string{
		titleField, ownerField, pipelineField, stageField, currencyField, probabilityField, expectedField, statusField, reasonField, sourceField, contactField, companyField,
	} {
		view[key] = d.Values[key]
	}
	return view
}

func (d *details) sides(id string, values, old record.Values) (current, past *Deal) {
	after := d.after
	after.updatedAt = d.now
	current = &Deal{ID: id, Values: values, state: after}
	if len(old) > 0 {
		past = &Deal{ID: id, Values: old, state: d.before}
	}
	return current, past
}

func beforeMoving(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	d := draft.Extra.(*details)
	if d.chosen == nil {
		return nil
	}
	current, past := d.sides(draft.Record.ID, draft.Values, previous(draft))
	if d.stageChanged {
		if err := stageChanging.Run(ctx, tx, &StageChange{current, past, d.from, d.chosen.stage}); err != nil {
			return err
		}
	}
	if !d.statusChanged {
		return nil
	}
	closing := &Closing{current, past, d.chosen.stage, d.chosen.reason}
	switch draft.Values[statusField] {
	case won:
		return winning.Run(ctx, tx, closing)
	case lost:
		return losing.Run(ctx, tx, closing)
	}
	return nil
}

func (d *details) afterMoving(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if d.chosen == nil || !d.statusChanged {
		return nil
	}
	current, past := d.sides(write.Record.ID, write.Values, d.old)
	closing := &Closing{current, past, d.chosen.stage, d.chosen.reason}
	switch write.Values[statusField] {
	case won:
		return wasWon.Run(ctx, tx, closing)
	case lost:
		return wasLost.Run(ctx, tx, closing)
	}
	return nil
}

func instant(moment *time.Time) any {
	if moment == nil {
		return nil
	}
	return clock.Text(*moment)
}
