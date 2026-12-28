package line_items

import (
	"context"
	"reflect"
	"slices"
	"time"

	"aphel/change"
	"aphel/clock"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/records"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	eventAdded     = "line_items.item_added"
	eventUpdated   = "line_items.item_updated"
	eventRemoved   = "line_items.item_removed"
	eventReordered = "line_items.items_reordered"
)

type summary struct {
	host     *host
	items    []lines.Item
	mode     lines.AmountMode
	subtotal decimal.Decimal
	discount decimal.Decimal
	total    decimal.Decimal
}

func (h *host) summarize(items []lines.Item, mode lines.AmountMode) *summary {
	s := &summary{host: h, items: items, mode: mode, total: lines.Total(items)}
	for index := range items {
		amounts := amountsOf(&items[index])
		s.subtotal, s.discount = s.subtotal.Add(amounts.Gross), s.discount.Add(amounts.Discount)
	}
	return s
}

func amountsOf(item *lines.Item) lines.Amounts {
	amounts, err := item.Line.Amounts()
	if err != nil {
		return lines.Amounts{Gross: item.Total}
	}
	return amounts
}

func summaryOf(ctx context.Context, subject change.Ref) (*summary, error) {
	h, err := hostOf(ctx, subject, false)
	if err != nil {
		return nil, err
	}
	mode, err := h.mode(ctx)
	if err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	items, err := itemsOf(ctx, db, subject)
	if err != nil {
		return nil, err
	}
	return h.summarize(items, mode), nil
}

type editing struct {
	*host
	tx    *database.Tx
	items []lines.Item
	mode  lines.AmountMode
	now   time.Time
}

func (h *host) edit(ctx context.Context, mode lines.AmountMode, work func(*editing) error) (*summary, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	e := &editing{host: h, mode: mode, now: clock.Now()}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		items, err := h.lock(ctx, tx)
		if err != nil {
			return err
		}
		e.tx, e.items = tx, items
		return work(e)
	})
	if err != nil {
		return nil, err
	}
	return h.summarize(e.items, mode), nil
}

func (e *editing) announce(ctx context.Context, event string, payload map[string]any, changes []change.Field) error {
	return change.Record(ctx, e.tx, change.Mutation{Record: &e.record, Type: event, Payload: payload, Changes: changes})
}

func changesBetween(before, after any) ([]change.Field, error) {
	changes, err := change.Between(before, after)
	for index := range changes {
		changes[index].Field = "item." + changes[index].Field
	}
	return changes, err
}

func (e *editing) project(ctx context.Context) error {
	if _, valid := lines.NormalizeMoney(lines.Total(e.items)); !valid {
		return fault.New(fault.Validation, "", "the record total exceeds the monetary limit")
	}
	totals := &lines.TotalsChanged{Record: e.record, Items: e.items, Mode: e.mode, At: e.now}
	projections, err := e.projections(ctx)
	if err != nil {
		return err
	}
	for _, projection := range projections {
		if err := projection.Apply(ctx, e.tx, totals); err != nil {
			return err
		}
	}
	return lines.Changed.Run(ctx, e.tx, totals)
}

func (e *editing) refresh(ctx context.Context) error {
	found, err := records.Locked(ctx, e.tx, e.entity, e.record.ID)
	if err != nil {
		return err
	}
	return e.read(found)
}

func tooMany() error {
	return fault.Newf(fault.Validation, "line_items_limit_reached", "a record has at most %d items", lines.MostLines)
}

func (e *editing) convert(item *lines.Item) {
	item.Rate, item.AmountBase = e.rate, money.Base(&item.Total, e.rate)
}

func (e *editing) append(ctx context.Context, written []lines.Line) error {
	position := 0
	for index := range e.items {
		position = max(position, e.items[index].Position+1)
	}
	added := make([]lines.Item, len(written))
	for index, line := range written {
		amount, err := total(&line)
		if err != nil {
			return err
		}
		added[index] = lines.Item{
			ID: clock.NewID(), Record: e.record, Line: line, Total: amount, Position: position + index,
			CreatedBy: records.Creator(ctx), CreatedAt: e.now, UpdatedAt: e.now,
		}
		e.convert(&added[index])
	}
	if err := insertItems(ctx, e.tx, added); err != nil {
		return err
	}
	for index := range added {
		shown := snapshot(&added[index])
		changes, err := changesBetween(nil, shown)
		if err != nil {
			return err
		}
		if err := e.announce(ctx, eventAdded, map[string]any{"item_id": added[index].ID, "item": shown}, changes); err != nil {
			return err
		}
	}
	e.items = append(e.items, added...)
	return nil
}

func (e *editing) announceRemoval(ctx context.Context, item *lines.Item) error {
	changes, err := changesBetween(snapshot(item), nil)
	if err != nil {
		return err
	}
	return e.announce(ctx, eventRemoved, map[string]any{"item_id": item.ID, "name": item.Line.Name}, changes)
}

func add(ctx context.Context, subject change.Ref, request *Request) (*lines.Item, error) {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return nil, err
	}
	mode, err := h.writableMode(ctx)
	if err != nil {
		return nil, err
	}
	written, err := resolved(ctx, nil, h.currency, []Request{*request})
	if err != nil {
		return nil, err
	}
	done, err := h.edit(ctx, mode, func(e *editing) error {
		if len(e.items) >= lines.MostLines {
			return tooMany()
		}
		if err := e.append(ctx, written); err != nil {
			return err
		}
		return e.project(ctx)
	})
	if err != nil {
		return nil, err
	}
	return &done.items[len(done.items)-1], nil
}

func replace(ctx context.Context, subject change.Ref, requests []Request) (*summary, error) {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return nil, err
	}
	return h.replace(ctx, requests)
}

func (h *host) replace(ctx context.Context, requests []Request) (*summary, error) {
	if len(requests) > lines.MostLines {
		return nil, tooMany()
	}
	mode, err := h.writableMode(ctx)
	if err != nil {
		return nil, err
	}
	written, err := resolved(ctx, nil, h.currency, requests)
	if err != nil {
		return nil, err
	}
	return h.edit(ctx, mode, func(e *editing) error {
		if err := deleteItems(ctx, e.tx, e.record); err != nil {
			return err
		}
		for index := range e.items {
			if err := e.announceRemoval(ctx, &e.items[index]); err != nil {
				return err
			}
		}
		e.items = []lines.Item{}
		if err := e.append(ctx, written); err != nil {
			return err
		}
		if err := e.project(ctx); err != nil {
			return err
		}
		return e.refresh(ctx)
	})
}

func placeOf(items []lines.Item, id string) int {
	return slices.IndexFunc(items, func(item lines.Item) bool { return item.ID == id })
}

func update(ctx context.Context, subject change.Ref, written string, expected *time.Time, request *Request) (*lines.Item, error) {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, itemMissing()
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	current, err := itemOf(ctx, db, subject, id)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, itemMissing()
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt); err != nil {
		return nil, err
	}
	mode, err := h.writableMode(ctx)
	if err != nil {
		return nil, err
	}
	wanted, err := resolved(ctx, &current.Line, h.currency, []Request{*request})
	if err != nil {
		return nil, err
	}
	changed := *current
	changed.Line = wanted[0]
	if changed.Total, err = total(&changed.Line); err != nil {
		return nil, err
	}
	if reflect.DeepEqual(snapshot(current), snapshot(&changed)) {
		return current, nil
	}
	_, err = h.edit(ctx, mode, func(e *editing) error {
		place := placeOf(e.items, id)
		if place < 0 {
			return itemMissing()
		}
		if err := crud.CheckVersion(&current.UpdatedAt, e.items[place].UpdatedAt); err != nil {
			return err
		}
		changed.UpdatedAt = e.now
		e.convert(&changed)
		return e.change(ctx, place, &changed)
	})
	return &changed, err
}

func (e *editing) change(ctx context.Context, place int, changed *lines.Item) error {
	changes, err := changesBetween(snapshot(&e.items[place]), snapshot(changed))
	if err != nil {
		return err
	}
	if err := updateItem(ctx, e.tx, changed); err != nil {
		return err
	}
	e.items[place] = *changed
	if err := e.announce(ctx, eventUpdated, map[string]any{"item_id": changed.ID, "name": changed.Line.Name, "changes": changes}, changes); err != nil {
		return err
	}
	return e.project(ctx)
}

func remove(ctx context.Context, subject change.Ref, written string) error {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return itemMissing()
	}
	mode, err := h.writableMode(ctx)
	if err != nil {
		return err
	}
	_, err = h.edit(ctx, mode, func(e *editing) error {
		place := placeOf(e.items, id)
		if place < 0 {
			return itemMissing()
		}
		removed := e.items[place]
		e.items = slices.Delete(e.items, place, place+1)
		if err := deleteItem(ctx, e.tx, &removed); err != nil {
			return err
		}
		if err := e.announceRemoval(ctx, &removed); err != nil {
			return err
		}
		return e.project(ctx)
	})
	return err
}

func reorder(ctx context.Context, subject change.Ref, written []string) (*summary, error) {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return nil, err
	}
	mode, err := h.mode(ctx)
	if err != nil {
		return nil, err
	}
	return h.edit(ctx, mode, func(e *editing) error {
		ordered := make([]lines.Item, 0, len(e.items))
		before, after := make([]string, len(e.items)), make([]string, 0, len(e.items))
		for index := range e.items {
			before[index] = e.items[index].ID
		}
		for _, text := range written {
			id, _ := clock.ParseID(text)
			place := placeOf(e.items, id)
			if place < 0 || slices.Contains(after, id) {
				break
			}
			ordered, after = append(ordered, e.items[place]), append(after, id)
		}
		if len(after) != len(before) || len(written) != len(before) {
			return fault.Field(invalidItem, "item_ids", "must list every item of the record exactly once")
		}
		if slices.Equal(before, after) {
			return nil
		}
		for index := range ordered {
			ordered[index].Position, ordered[index].UpdatedAt = index, e.now
		}
		e.items = ordered
		if err := placeItems(ctx, e.tx, e.record, after, e.now); err != nil {
			return err
		}
		return e.announce(ctx, eventReordered, map[string]any{"item_ids": after}, []change.Field{{Field: "item_order", Old: before, New: after}})
	})
}

func applyTotal(ctx context.Context, subject change.Ref) (*summary, error) {
	h, err := hostOf(ctx, subject, true)
	if err != nil {
		return nil, err
	}
	if err := h.amountWritable(); err != nil {
		return nil, err
	}
	if !h.projects {
		return nil, fault.New(fault.Validation, "", "the record owner does not support applying item totals")
	}
	done, err := h.edit(ctx, lines.FromItems, func(e *editing) error {
		if len(e.items) == 0 {
			return fault.New(fault.Validation, "record_has_no_items", "the record has no items to sum")
		}
		if err := e.project(ctx); err != nil {
			return err
		}
		return e.refresh(ctx)
	})
	if err != nil {
		return nil, err
	}
	done.mode, err = chosenMode(ctx)
	return done, err
}
