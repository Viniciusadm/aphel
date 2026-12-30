package quotes

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	lines "aphel/contracts/line_items"
	"aphel/contracts/pricing"
	"aphel/database"
	"aphel/fault"
	"aphel/fields"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

type work struct {
	asked    *request
	previous *quote

	before   *quote
	next     *quote
	old      []item
	rows     []item
	today    clock.Day
	problems fault.Problems
	settled  record.Values
	returned bool
}

var settling = &record.Hooks{Types: []string{kind}, Saving: settle, Deleting: cascade}

func workOf(draft *record.Draft) *work {
	if known, given := draft.Extra.(*work); given {
		return known
	}
	asked := &request{}
	read := func(key string) payload.Optional[string] {
		written, given := draft.Values[key]
		if draft.Before != nil && reflect.DeepEqual(written, draft.Before.Values[key]) {
			given = false
		}
		text, isText := written.(string)
		if !isText {
			return payload.Optional[string]{Set: given}
		}
		return payload.Optional[string]{Set: given, Value: &text}
	}
	asked.Title, asked.OwnerID, asked.ValidUntil, asked.DealID = read(titleField), read(ownerField), read(validField), read(dealField).Value
	known := &work{asked: asked}
	draft.Extra = known
	return known
}

func settle(ctx context.Context, tx *database.Tx, draft *record.Draft) error {
	w := workOf(draft)
	now := clock.Moment{Time: clock.Now()}
	var err error
	switch {
	case w.previous != nil:
		err = w.renew(ctx, draft, now)
	case draft.Before == nil:
		err = w.begin(ctx, draft, now)
	default:
		err = w.revise(ctx, tx, draft, now)
	}
	if err != nil {
		return err
	}
	maps.Copy(draft.Values, w.next.values())
	w.settled = maps.Clone(draft.Values)
	return nil
}

func (q *quote) values() record.Values {
	return record.Values{
		titleField: q.Title, "number": q.Number, "version": q.Version, "is_current": q.Current, statusField: string(q.Status), dealField: q.DealID,
		contactField: optional(q.ContactID), companyField: optional(q.CompanyID), ownerField: optional(q.OwnerID), "currency": q.Currency,
		subtotalField: q.Subtotal.InexactFloat64(), discountField: q.DiscountTotal.InexactFloat64(), taxField: q.TaxTotal.InexactFloat64(), totalField: q.Total.InexactFloat64(),
		validField: dayText(q.ValidUntil), "exceeds_discount_limit": q.Exceeds, termsField: optional(q.Terms), notesField: optional(q.Notes),
	}
}

func optional(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

func dayText(day *clock.Day) any {
	if day == nil {
		return nil
	}
	return day.String()
}

func (w *work) begin(ctx context.Context, draft *record.Draft, now clock.Moment) error {
	id, valid := clock.ParseID(chosen(w.asked.DealID))
	if !valid {
		return fault.Field(invalid, dealField, "must be a valid deal id")
	}
	deal, err := findDeal(ctx, id)
	if err != nil {
		return err
	}
	if !deal.open {
		return refusedMove("the deal is already won or lost; quotes can only be created for open deals")
	}
	settings, err := readSettings(ctx)
	if err != nil {
		return err
	}
	if w.today, err = today(ctx); err != nil {
		return err
	}
	base := &quote{
		ID: draft.Record.ID, DealID: deal.id, Version: 1, Current: true, Status: drafting, OwnerID: records.Creator(ctx), CreatedBy: records.Creator(ctx), ContactID: deal.contactID,
		CompanyID: deal.companyID, Currency: deal.currency, ValidUntil: settings.expiry(w.today), Terms: settings.Terms, DiscountKind: lines.NoDiscount, CreatedAt: now, UpdatedAt: now,
	}
	if !w.asked.Title.Set {
		w.asked.Title = payload.Optional[string]{Set: true, Value: &deal.title}
	}
	if err := w.apply(ctx, base); err != nil {
		return err
	}
	if !w.asked.ListID.Set {
		if err := w.usualList(ctx); err != nil {
			return err
		}
	}
	written, err := w.written(ctx)
	if err != nil {
		return err
	}
	return w.price(ctx, written, false)
}

func (w *work) apply(ctx context.Context, base *quote) error {
	next := *base
	w.next, w.problems = &next, nil
	return (&revision{w.next, base, w.today, &w.problems}).apply(ctx, w.asked)
}

func (w *work) usualList(ctx context.Context) error {
	provider, found, err := module.Provider[pricing.Lists](ctx)
	if err != nil || !found {
		return err
	}
	usual, err := provider.DefaultFor(ctx, pricing.Selection{Currency: w.next.Currency, CompanyID: w.next.CompanyID, On: w.today.Time})
	if usual != nil {
		w.next.ListID = &usual.ID
	}
	return err
}

func (w *work) written(ctx context.Context) ([]itemRequest, error) {
	if w.asked.FromLines != nil && *w.asked.FromLines {
		provider, found, err := module.Provider[lines.Lines](ctx)
		if err != nil || !found {
			return nil, err
		}
		rows, err := provider.Rows(ctx, change.Ref{Type: crm.Deal, ID: w.next.DealID})
		return fromLines(rows), err
	}
	if w.asked.Items == nil {
		return nil, nil
	}
	return *w.asked.Items, nil
}

func (w *work) price(ctx context.Context, written []itemRequest, again bool) (err error) {
	o := &offer{currency: w.next.Currency, listID: w.next.ListID, on: w.today, reprice: again, problems: &w.problems}
	if w.rows, err = o.resolve(ctx, written); err != nil {
		return err
	}
	return w.total(ctx)
}

func (w *work) total(ctx context.Context) error {
	found, err := w.next.add(w.rows)
	if err != nil {
		return err
	}
	limit, err := w.next.limit(ctx)
	w.next.Exceeds = found.exceed(w.rows, limit)
	return err
}

func (w *work) revise(ctx context.Context, tx *database.Tx, draft *record.Draft, now clock.Moment) (err error) {
	w.before = draft.Before.Beside.(*quote)
	if err := w.before.editable(); err != nil {
		return err
	}
	if w.today, err = today(ctx); err != nil {
		return err
	}
	if w.old, err = itemsOf(ctx, tx, w.before.ID); err != nil {
		return err
	}
	if err := w.apply(ctx, w.before); err != nil {
		return err
	}
	w.next.UpdatedAt = now
	again := w.asked.Reprice != nil && *w.asked.Reprice
	switch {
	case w.asked.Items != nil:
		return w.price(ctx, *w.asked.Items, again)
	case again || !same(w.next.ListID, w.before.ListID):
		return w.price(ctx, asWritten(w.old), again)
	}
	w.rows = slices.Clone(w.old)
	return w.total(ctx)
}

func same(left, right *string) bool { return optional(left) == optional(right) }

func (w *work) renew(ctx context.Context, draft *record.Draft, now clock.Moment) error {
	known := w.previous
	w.next = &quote{
		ID: draft.Record.ID, DealID: known.DealID, Number: known.Number, Version: known.Version + 1, Current: true, Title: known.Title, Status: drafting, OwnerID: known.OwnerID,
		ContactID: known.ContactID, CompanyID: known.CompanyID, Currency: known.Currency, ListID: known.ListID, ValidUntil: known.ValidUntil, Terms: known.Terms, Notes: known.Notes,
		DiscountKind: known.DiscountKind, DiscountValue: known.DiscountValue, CreatedBy: records.Creator(ctx), CreatedAt: now, UpdatedAt: now,
	}
	w.rows = slices.Clone(w.old)
	w.old = nil
	return w.total(ctx)
}

func (q *quote) editable() error {
	switch {
	case !q.Current:
		return notCurrent("only the current version of a quote can change; create a new version")
	case q.Status == pending:
		return awaiting("the quote is waiting for approval and cannot change")
	case q.Status != drafting && q.Status != approved:
		return fault.New(fault.Conflict, "quote_not_editable", "the quote was already sent or closed; create a new version to change it")
	}
	return nil
}

var changeableByHooks = []string{titleField, ownerField, validField, termsField, notesField}

func (w *work) restate(ctx context.Context, draft *record.Draft) error {
	asked := &request{}
	targets := map[string]*payload.Optional[string]{
		titleField: &asked.Title, ownerField: &asked.OwnerID, validField: &asked.ValidUntil, termsField: &asked.Terms, notesField: &asked.Notes,
	}
	changed := false
	for _, key := range slices.Sorted(maps.Keys(draft.Values)) {
		value := draft.Values[key]
		if known := draft.Entity.Field(key); known != nil && known.Contributed() || reflect.DeepEqual(value, w.settled[key]) {
			continue
		}
		if !slices.Contains(changeableByHooks, key) {
			return fault.Newf(fault.Internal, "", "record_saving_unsupported: %s records do not accept the system field %s changed while saving", kind, key)
		}
		*targets[key], changed = payload.Optional[string]{Set: true}, true
		if text, isText := value.(string); isText {
			targets[key].Value = &text
		}
	}
	if !changed {
		return nil
	}
	base := *w.next
	if err := (&revision{w.next, &base, w.today, &w.problems}).apply(ctx, asked); err != nil {
		return err
	}
	maps.Copy(draft.Values, w.next.values())
	return nil
}

func prepare(ctx context.Context, _ *database.Tx, draft *record.Draft, problems *fault.Problems) (record.WriteHook, error) {
	w := draft.Extra.(*work)
	if err := w.restate(ctx, draft); err != nil {
		return nil, err
	}
	delete(draft.Values, termsField)
	delete(draft.Values, notesField)
	*problems = append(*problems, w.problems...)
	if draft.Mode == record.Creating {
		for _, key := range []string{subtotalField, discountField, taxField, totalField} {
			if draft.Values[key] == float64(0) {
				delete(draft.Values, key)
			}
		}
		if !w.next.Exceeds {
			delete(draft.Values, "exceeds_discount_limit")
		}
		return w.created, nil
	}
	changes, err := w.changes()
	if err != nil || len(changes) == 0 {
		return nil, err
	}
	return w.updated, nil
}

func (w *work) changes() ([]change.Field, error) {
	if w.before == nil {
		return change.Between(nil, w.next.snapshotWith(w.rows))
	}
	after := *w.next
	after.Status = w.before.Status
	return change.Between(w.before.snapshotWith(w.old), after.snapshotWith(w.rows))
}

func storing(ctx context.Context, tx *database.Tx, saved *record.Draft) (err error) {
	w := saved.Extra.(*work)
	if w.before == nil {
		if w.previous == nil {
			w.next.Number, err = nextNumber(ctx, tx)
			saved.Values["number"] = w.next.Number
		}
		return err
	}
	if w.returned = w.before.Status == approved; w.returned {
		w.next.Status, saved.Values[statusField] = drafting, string(drafting)
	}
	return replaceItems(ctx, tx, w.next, w.rows)
}

func columns(_ context.Context, saved *record.Draft, _ []change.Field) map[string]any {
	w := saved.Extra.(*work)
	written := quotes.Written(w.next, w.before == nil)
	if w.before != nil {
		delete(written, "updated_at")
	}
	return written
}

func (w *work) created(ctx context.Context, tx *database.Tx, write *record.Write) error {
	if err := replaceItems(ctx, tx, w.next, w.rows); err != nil {
		return err
	}
	return w.updated(ctx, tx, write)
}

func (w *work) updated(_ context.Context, _ *database.Tx, write *record.Write) error {
	changes, err := w.changes()
	for _, known := range write.Changes {
		owned := write.Entity.Field(known.Field)
		if strings.HasPrefix(known.Field, fields.CustomPrefix+".") || owned != nil && owned.Contributed() {
			changes = append(changes, known)
		}
	}
	if w.returned {
		changes = append(changes, became(approved, drafting)...)
	}
	write.Changes = changes
	return err
}

func announce(ctx context.Context, tx *database.Tx, write *record.Write) error {
	w := write.Extra.(*work)
	if w.before == nil {
		mutation := change.Mutation{Record: &write.Record, Type: "quote.created", Payload: w.next.payload(), Changes: write.Changes}
		if w.previous != nil {
			mutation.Type = "quote.version_created"
			mutation.Payload = w.next.payload(map[string]any{"previous_id": w.previous.ID, "previous_version": w.previous.Version, "previous_status": w.previous.Status})
		}
		return change.Record(ctx, tx, mutation)
	}
	if w.returned {
		if err := cancelApprovals(ctx, tx, write.Record, "the quote changed after approval"); err != nil {
			return err
		}
	}
	return change.Record(ctx, tx, change.Mutation{
		Record: &write.Record, Type: "quote.updated", Payload: w.next.payload(records.ChangesPayload(write.Changes).(map[string]any)), Changes: write.Changes,
	})
}

type erasing struct{}

func cascade(ctx context.Context, tx *database.Tx, owner *record.Entity, subject change.Ref) error {
	reason := "the quote was deleted"
	if _, inside := ctx.Value(erasing{}).(*quote); inside {
		return cancelApprovals(ctx, tx, subject, reason)
	}
	main, err := lock(ctx, tx, subject.ID)
	if err != nil {
		return err
	}
	versions, err := versionsOf(ctx, tx, "FOR UPDATE", main.Number)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(versions, func(known version) bool { return known.Status == accepted }) {
		return fault.New(fault.Conflict, codeAccepted, "an accepted quote cannot be deleted")
	}
	if err := closeLinks(ctx, tx, main.Number); err != nil {
		return err
	}
	inside := context.WithValue(ctx, erasing{}, main)
	slices.Reverse(versions)
	for _, known := range versions {
		if known.ID == main.ID {
			continue
		}
		if err := records.Discard(inside, tx, owner, known.ID); err != nil {
			return err
		}
	}
	return cancelApprovals(ctx, tx, subject, reason)
}

func removed(ctx context.Context, _ *database.Tx, write *record.Write) (err error) {
	if main, inside := ctx.Value(erasing{}).(*quote); inside {
		write.Extra, write.Changes = main, nil
		return nil
	}
	write.Changes, err = change.Between(write.Extra.(*quote).snapshot(), nil)
	return err
}

func payloadOf(verb string, write *record.Write) any {
	if verb != "deleted" {
		return nil
	}
	main := write.Extra.(*quote)
	return map[string]any{titleField: main.Title, "number": main.Number, dealField: main.DealID}
}

func newVersion(ctx context.Context, written string) (string, error) {
	if err := access.Require(ctx, crm.CreateQuotes); err != nil {
		return "", err
	}
	known, err := find(ctx, crm.UpdateQuotes, written)
	if err != nil {
		return "", err
	}
	stale := notCurrent("a new version can only be created from the current one")
	if !known.Current {
		return "", stale
	}
	if known.Status == accepted {
		return "", fault.New(fault.Conflict, codeAccepted, "the quote was already accepted")
	}
	var created string
	err = transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		registry, err := module.Registry(ctx)
		if err != nil {
			return err
		}
		owner, err := registry.Require(kind)
		if err != nil {
			return err
		}
		locked, err := records.Locked(ctx, tx, owner, known.ID)
		if err != nil {
			return err
		}
		if locked == nil || !locked.Beside.(*quote).Current {
			return stale
		}
		rows, err := itemsOf(ctx, tx, known.ID)
		if err != nil {
			return err
		}
		if err := cancelApprovals(ctx, tx, known.ref(), "a new version of the quote was created"); err != nil {
			return err
		}
		if err := retire(ctx, tx, known.Number); err != nil {
			return err
		}
		write, err := records.CreateIn(ctx, tx, owner, &records.Input{
			Values: record.Values{}, Custom: locked.Custom, Extra: &work{previous: known, old: rows}, Derived: true, Copied: true,
		})
		if err == nil {
			created = write.Record.ID
		}
		return err
	})
	return created, err
}
