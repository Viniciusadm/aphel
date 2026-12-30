package line_items

import (
	"context"

	"aphel/access"
	"aphel/change"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/query"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

const (
	amountMode  = "amount_mode"
	amountShown = "amount"
)

type host struct {
	entity   *record.Entity
	mapping  lines.Mapping
	record   change.Ref
	policy   *fields.Policy
	amount   *decimal.Decimal
	rate     *decimal.Decimal
	currency string
	projects bool
}

func itemMissing() error {
	return fault.New(fault.NotFound, "line_item_not_found", "line item was not found")
}

func hostOf(ctx context.Context, subject change.Ref, writes bool) (*host, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(subject.Type)
	if err != nil {
		return nil, err
	}
	if _, enabled, err := module.EnabledEntity(ctx, subject.Type); err != nil {
		return nil, err
	} else if !enabled {
		return nil, module.Disabled()
	}
	mapping, hosts := lines.MappingOf(entity)
	permission := entity.Read
	if writes {
		permission = entity.Update
	}
	if !hosts || permission == "" {
		return nil, itemMissing()
	}
	h := &host{entity: entity, mapping: mapping, record: subject}
	if err := h.authorize(ctx, permission); err != nil {
		return nil, err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if h.policy, err = fields.PolicyFor(ctx, scope, entity); err != nil {
		return nil, err
	}
	for _, key := range h.keys() {
		if h.policy.Key(key) == fields.Hidden {
			return nil, fields.Hidden.Check(key)
		}
	}
	found, err := records.Read(ctx, entity, subject.ID)
	if err != nil {
		return nil, err
	}
	if err := h.read(found); err != nil {
		return nil, err
	}
	projections, err := h.projections(ctx)
	h.projects = len(projections) > 0
	return h, err
}

func (h *host) keys() []string {
	keys := []string{h.mapping.CurrencyField}
	for _, optional := range []*string{h.mapping.AmountField, h.mapping.RateField} {
		if optional != nil {
			keys = append(keys, *optional)
		}
	}
	return keys
}

func (h *host) authorize(ctx context.Context, permission access.Permission) error {
	if err := access.Require(ctx, permission); err != nil {
		return err
	}
	allowed, err := query.Allows(ctx, h.entity, permission, h.record.ID)
	if err == nil && !allowed {
		err = itemMissing()
	}
	return err
}

func (h *host) read(found *record.Snapshot) error {
	if found == nil {
		return itemMissing()
	}
	value := func(key string) any {
		if known, held := found.Values[key]; held {
			return known
		}
		return found.Custom[key]
	}
	h.currency, _ = value(h.mapping.CurrencyField).(string)
	if h.currency == "" {
		return fault.New(fault.Validation, "", "the record must have a currency")
	}
	h.amount, h.rate = nil, nil
	if h.mapping.AmountField != nil {
		h.amount = decimalOf(value(*h.mapping.AmountField))
	}
	if h.mapping.RateField != nil {
		h.rate = decimalOf(value(*h.mapping.RateField))
	}
	return nil
}

func decimalOf(value any) *decimal.Decimal {
	if value == nil {
		return nil
	}
	parsed, err := decimal.NewFromString(lines.InputText(value))
	if err != nil {
		return nil
	}
	return &parsed
}

func (h *host) projections(ctx context.Context) ([]*lines.Projection, error) {
	declared, err := module.Extensions[*lines.Projection](ctx)
	if err != nil {
		return nil, err
	}
	var mine []*lines.Projection
	for _, known := range declared {
		if known.RecordType == h.record.Type {
			mine = append(mine, known)
		}
	}
	return mine, nil
}

func (h *host) lock(ctx context.Context, tx *database.Tx) ([]lines.Item, error) {
	found, err := records.Locked(ctx, tx, h.entity, h.record.ID)
	if err != nil {
		return nil, err
	}
	expected := h.currency
	if err := h.read(found); err != nil {
		return nil, err
	}
	if h.currency != expected {
		return nil, fault.New(fault.Conflict, "", "the record currency changed; reload the items")
	}
	return itemsOf(ctx, tx, h.record)
}

func chosenMode(ctx context.Context) (lines.AmountMode, error) {
	chosen, err := module.SettingsOf(ctx, lines.Key)
	if err == nil && chosen.Text(amountMode) == string(lines.FromItems) {
		return lines.FromItems, nil
	}
	return lines.Manual, err
}

func (h *host) mode(ctx context.Context) (lines.AmountMode, error) {
	if !h.projects {
		return lines.Manual, nil
	}
	return chosenMode(ctx)
}

func (h *host) amountWritable() error {
	if h.mapping.AmountField == nil {
		return nil
	}
	return h.policy.Key(*h.mapping.AmountField).Check(amountShown)
}

func (h *host) writableMode(ctx context.Context) (lines.AmountMode, error) {
	mode, err := h.mode(ctx)
	if err == nil && mode == lines.FromItems {
		err = h.amountWritable()
	}
	return mode, err
}
