package line_items

import (
	"context"
	"strings"
	"time"

	"aphel/change"
	"aphel/contracts/configuration"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fault"
	"aphel/module"
	"aphel/payload"
	"aphel/portable"
	"aphel/record"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	sectionKey   = "line_items"
	settingsKind = "line_item_settings"
)

type provider struct{}

func (provider) Summary(ctx context.Context, subject change.Ref) (*lines.Summary, error) {
	found, err := summaryOf(ctx, subject)
	if err != nil {
		return nil, err
	}
	return &lines.Summary{Currency: found.host.currency, Items: found.items, Subtotal: found.subtotal, Discount: found.discount, Total: found.total}, nil
}

func (provider) Rows(ctx context.Context, subject change.Ref) ([]lines.Item, error) {
	found, err := summaryOf(ctx, subject)
	if err != nil {
		return nil, err
	}
	return found.items, nil
}

func (provider) Managed(ctx context.Context, subject change.Ref) (bool, error) {
	h := &host{record: subject}
	declared, err := h.projections(ctx)
	if err != nil || len(declared) == 0 {
		return false, err
	}
	mode, err := chosenMode(ctx)
	if err != nil || mode != lines.FromItems {
		return false, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return hasItems(ctx, db, subject)
}

func (provider) SyncRate(ctx context.Context, tx *database.Tx, subject change.Ref, rate *decimal.Decimal) error {
	return syncRate(ctx, tx, subject, rate)
}

func (provider) Rebase(ctx context.Context, tx *database.Tx, subject change.Ref, factor decimal.Decimal) error {
	return rebase(ctx, tx, subject, factor)
}

func (provider) Replace(ctx context.Context, subject change.Ref, items []lines.Line) (bool, error) {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return false, err
	}
	var ids []string
	for index := range items {
		if id := items[index].ProductID; id != nil {
			ids = append(ids, *id)
		}
	}
	products, err := lines.CatalogItems(ctx, ids)
	if err != nil {
		return false, err
	}
	requests := make([]Request, len(items))
	for index := range items {
		keeps := false
		if id := items[index].ProductID; id != nil {
			known, found := products[*id]
			keeps = found && known.Active && known.Currency == h.currency
		}
		requests[index] = requestOf(&items[index], keeps)
	}
	done, err := h.replace(ctx, requests)
	return err == nil && done.managed(), err
}

func keepCurrency(ctx context.Context, tx *database.Tx, write *record.Write) error {
	mapping, hosts := lines.MappingOf(write.Entity)
	if write.Mode != record.Updating || !hosts || write.Changed(mapping.CurrencyField) == nil {
		return nil
	}
	held, err := hasItems(ctx, tx, write.Record)
	if err != nil || !held {
		return err
	}
	failure := fault.Field("the currency of a record with items cannot be changed", mapping.CurrencyField, "remove the items of the record before changing its currency")
	failure.Code = "record_currency_has_items"
	return failure
}

func purge(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
	return deleteItems(ctx, tx, subject)
}

type content struct {
	_          payload.Strict
	AmountMode *string `json:"amount_mode"`
}

func (c content) mode() (lines.AmountMode, bool) {
	if c.AmountMode == nil {
		return "", true
	}
	mode := lines.AmountMode(strings.TrimSpace(*c.AmountMode))
	return mode, mode == lines.Manual || mode == lines.FromItems
}

var section = &portable.Section[content]{Name: sectionKey, Place: 55, Read: exported, Check: checkSection, Steps: steps}

func exported(ctx context.Context) (any, error) {
	mode, err := chosenMode(ctx)
	return map[string]any{amountMode: mode}, err
}

func checkSection(_ context.Context, _ *configuration.Package, written content, issues *portable.Issues) error {
	if _, valid := written.mode(); !valid {
		issues.Add(amountMode, "invalid_amount_mode", "must be manual or items")
	}
	return nil
}

func steps(ctx context.Context, _ *configuration.Package, written content, _ time.Time) ([]portable.Step, error) {
	wanted, valid := written.mode()
	if !valid {
		return nil, fault.New(fault.Validation, "", "must be manual or items")
	}
	current, err := chosenMode(ctx)
	if err != nil {
		return nil, err
	}
	step := portable.Step{Item: configuration.NewItem(sectionKey, settingsKind, "settings", "Line item settings")}
	if wanted == "" || wanted == current {
		step.Item = step.Item.Compared(nil)
		return []portable.Step{step}, nil
	}
	step.Item = step.Item.Compared([]configuration.Change{{Property: amountMode, Current: current, Proposed: wanted}})
	step.Write = func(ctx context.Context, tx *database.Tx, _ *configuration.Run) error {
		return saveMode(ctx, tx, wanted)
	}
	return []portable.Step{step}, nil
}

type subjectInput struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type replaceInput struct {
	RecordType string    `json:"record_type"`
	RecordID   string    `json:"record_id"`
	Items      []Request `json:"items"`
}

var operations = []any{
	module.Handle(module.Operation[subjectInput, *summaryResponse]{Key: "line_items.list"},
		module.Spec{Description: "Line items and totals of a record: { record_type, record_id }", Effect: module.Reads},
		func(ctx context.Context, input subjectInput) (*summaryResponse, error) {
			subject, err := subjectOf(input.RecordType, input.RecordID)
			if err != nil {
				return nil, err
			}
			return shownSummary(summaryOf(ctx, subject))
		}),
	module.Handle(module.Operation[replaceInput, *summaryResponse]{Key: "line_items.replace"},
		module.Spec{
			Description: "Replace all line items of a record: { record_type, record_id, items: [{ product_id?, name?, unit?, quantity?, unit_price?, discount_type?: none|percent|amount, discount_value?, tax_percent?, recurrence?: none|monthly|quarterly|yearly, term_months? }] }",
			Effect:      module.Writes, Durable: true,
		},
		func(ctx context.Context, input replaceInput) (*summaryResponse, error) {
			subject, err := subjectOf(input.RecordType, input.RecordID)
			if err != nil {
				return nil, err
			}
			return shownSummary(replace(ctx, subject, input.Items))
		}),
}
