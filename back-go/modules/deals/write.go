package deals

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/deals"
	lines "aphel/contracts/line_items"
	"aphel/contracts/money"
	"aphel/contracts/workflow"
	"aphel/database"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/module"
	"aphel/organization"
	"aphel/period"
	"aphel/record"
	"aphel/records"

	"github.com/shopspring/decimal"
)

type state struct {
	deals.Revenue
	amount    *decimal.Decimal
	note      *string
	closedAt  *time.Time
	enteredAt time.Time
	createdAt time.Time
	updatedAt time.Time
}

type details struct {
	given      map[string]bool
	asked      record.Values
	transition bool
	renewalOf  *string

	old           record.Values
	settled       record.Values
	problems      fault.Problems
	failure       error
	homeless      bool
	now           time.Time
	before, after state
	chosen        *target
	from          *workflow.PipelineStage
	stageChanged  bool
	statusChanged bool
}

func detailsOf(draft *record.Draft) *details {
	if known, given := draft.Extra.(*details); given {
		return known
	}
	known := &details{given: map[string]bool{}, asked: record.Values{}}
	for key, value := range draft.Values {
		known.given[key] = draft.Before == nil || !reflect.DeepEqual(value, draft.Before.Values[key])
	}
	draft.Extra = known
	return known
}

var settling = &record.Hooks{Types: []string{kind}, Saving: settle}

func settle(ctx context.Context, _ *database.Tx, draft *record.Draft) error {
	d := detailsOf(draft)
	d.now = clock.Now()
	d.before = state{enteredAt: d.now, createdAt: d.now, updatedAt: d.now}
	d.before.RenewalOf, d.old = d.renewalOf, previous(draft)
	if draft.Before != nil {
		d.before = stateIn(draft.Before.Beside)
	}
	for _, key := range resolved {
		if d.given[key] {
			d.asked[key] = draft.Values[key]
		}
	}
	if err := d.resolve(ctx, draft); err != nil {
		return err
	}
	d.settled = maps.Clone(draft.Values)
	return nil
}

func previous(draft *record.Draft) record.Values {
	if draft.Before == nil {
		return record.Values{}
	}
	return draft.Before.Values
}

func (d *details) resolve(ctx context.Context, draft *record.Draft) error {
	old := previous(draft)
	d.problems, d.failure, d.homeless, d.chosen, d.stageChanged, d.statusChanged = nil, nil, false, nil, false, false
	d.after = d.before
	for _, key := range resolved {
		draft.Values[key] = old[key]
	}
	if err := d.price(ctx, draft, old); err != nil || d.failure != nil {
		return err
	}
	found, err := d.target(ctx, old)
	if err != nil {
		return err
	}
	if found == nil || draft.Before == nil && len(d.problems) > 0 || d.transition && len(d.problems) > 0 {
		return nil
	}
	d.chosen = found
	d.enter(draft.Values, old, found, d.now)
	draft.Values[closedField] = nil
	if d.after.closedAt != nil {
		draft.Values[closedField] = field.MomentText(*d.after.closedAt)
	}
	return nil
}

func (d *details) price(ctx context.Context, draft *record.Draft, old record.Values) error {
	if draft.Before == nil {
		profile, err := organization.Find(ctx)
		if err != nil {
			return err
		}
		draft.Values[currencyField] = profile.Currency
	}
	if d.given[currencyField] {
		code, isText := d.asked[currencyField].(string)
		if normal, valid := money.Code(code); isText && valid {
			draft.Values[currencyField] = normal
		} else {
			d.problems.Check(currencyField, "must be an ISO 4217 code with three letters")
		}
	}
	if !d.given[amountField] {
		return nil
	}
	amount, valid := parseAmount(d.asked[amountField])
	if !valid {
		d.problems.Check(amountField, "must be a non-negative number with at most 2 decimal places")
		return nil
	}
	d.after.amount = amount
	draft.Values[amountField] = cell(amount)
	if draft.Before == nil || equal(amount, d.before.amount) {
		return nil
	}
	provider, found, err := module.Provider[lines.Lines](ctx)
	if err != nil || !found {
		return err
	}
	managed, err := provider.Managed(ctx, draft.Record)
	if managed {
		d.failure = fault.Field("the amount of this deal is the sum of its items", amountField, "is calculated from the items of the deal")
		fault.From(d.failure).Code = "deal_amount_managed_by_items"
	}
	return err
}

func parseAmount(value any) (*decimal.Decimal, bool) {
	text := lines.InputText(value)
	if text == "" {
		return nil, true
	}
	number, err := decimal.NewFromString(text)
	if err != nil {
		return nil, false
	}
	amount := number.RoundBank(2)
	return &amount, !amount.IsNegative() && amount.LessThan(decimal.New(1, 16))
}

func cell(number *decimal.Decimal) any {
	if number == nil {
		return nil
	}
	return number.InexactFloat64()
}

func equal(left, right *decimal.Decimal) bool {
	return left == right || left != nil && right != nil && left.Equal(*right)
}

func (d *details) disturbed(draft *record.Draft) bool {
	if len(draft.Custom) > 0 {
		return true
	}
	return !reflect.DeepEqual(d.settled, draft.Values)
}

func (d *details) restate(draft *record.Draft) (again bool) {
	d.transition = false
	for _, key := range resolved {
		if value := draft.Values[key]; !reflect.DeepEqual(value, d.settled[key]) {
			d.given[key], d.asked[key], again = true, value, true
		}
	}
	return again
}

func prepare(ctx context.Context, tx *database.Tx, draft *record.Draft, problems *fault.Problems) (record.WriteHook, error) {
	d := draft.Extra.(*details)
	if d.disturbed(draft) && d.restate(draft) {
		if err := d.resolve(ctx, draft); err != nil {
			return nil, err
		}
	}
	if d.failure != nil {
		return nil, d.failure
	}
	d.datesInOrder(draft.Values, problems)
	if *problems = append(*problems, d.problems...); d.homeless && len(*problems) == 0 {
		return nil, homeless()
	}
	if err := d.noteAllowed(ctx, draft.Entity); err != nil || len(*problems) > 0 {
		return nil, err
	}
	if err := d.convert(ctx, draft); err != nil {
		return nil, err
	}
	if err := d.refreshContract(ctx, draft); err != nil {
		return nil, err
	}
	d.place(draft.Values)
	if draft.Mode == record.Updating && reflect.DeepEqual(d.before.note, d.after.note) && len(records.Between(draft.Entity, previous(draft), draft.Values)) == 0 {
		return nil, nil
	}
	return d.store, nil
}

func (d *details) datesInOrder(values record.Values, problems *fault.Problems) {
	if !d.given[contractStartField] && !d.given[contractEndField] {
		return
	}
	d.after.ContractStart, d.after.ContractEnd = dayIn(values, contractStartField), dayIn(values, contractEndField)
	if start, end := d.after.ContractStart, d.after.ContractEnd; start != nil && end != nil && end.Before(*start) {
		problems.Check(contractEndField, "must be on or after contract_start")
	}
}

func dayIn(values record.Values, key string) *time.Time {
	text, _ := values[key].(string)
	day, valid := clock.ParseDay(text)
	if !valid {
		return nil
	}
	return &day.Time
}

func dayText(day *time.Time) any {
	if day == nil {
		return nil
	}
	return day.Format(time.DateOnly)
}

func (d *details) noteAllowed(ctx context.Context, owner *record.Entity) error {
	if !d.given[noteField] || d.given[reasonField] {
		return nil
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	policy, err := fields.PolicyFor(ctx, scope, owner)
	if err != nil || !policy.Restricts() {
		return err
	}
	return policy.CheckWrites([]string{reasonField}, nil)
}

func (d *details) convert(ctx context.Context, draft *record.Draft) error {
	old, code := previous(draft), written(draft.Values, currencyField)
	moved := code != old[currencyField]
	frozen := !moved && draft.Values[statusField] != open && old[statusField] != open && d.after.ExchangeRate != nil
	if !frozen {
		converter, err := module.Require[money.Converter](ctx, "money_unavailable", "money is unavailable")
		if err != nil {
			return err
		}
		conversion, err := converter.Conversion(ctx, code)
		if err != nil {
			return err
		}
		if moved && !conversion.Enabled {
			return money.NotEnabled(code)
		}
		d.after.ExchangeRate = conversion.Rate
	}
	d.after.AmountBase = money.Base(d.after.amount, d.after.ExchangeRate)
	return nil
}

func (d *details) refreshContract(ctx context.Context, draft *record.Draft) error {
	if draft.Mode == record.Creating {
		return nil
	}
	becameWon := d.statusChanged && draft.Values[statusField] == won
	restarted := !reflect.DeepEqual(dayText(d.before.ContractStart), dayText(d.after.ContractStart)) && !d.given[contractEndField]
	if !becameWon && !restarted {
		return nil
	}
	calculate, found, err := module.Provider[deals.RevenueCalculator](ctx)
	if err != nil || !found {
		return err
	}
	provider, found, err := module.Provider[lines.Lines](ctx)
	if err != nil || !found {
		return err
	}
	items, err := provider.Rows(access.With(ctx, access.System()), draft.Record)
	if err != nil {
		return err
	}
	var wonOn *time.Time
	if draft.Values[statusField] == won && d.after.closedAt != nil {
		if wonOn, err = localDay(ctx, *d.after.closedAt); err != nil {
			return err
		}
	}
	calculate(&d.after.Revenue, items, wonOn)
	return nil
}

func localDay(ctx context.Context, moment time.Time) (*time.Time, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	zone, known := clock.Zone(profile.Timezone)
	if !known {
		zone = time.UTC
	}
	day := period.LocalDay(moment, zone)
	return &day, nil
}

func (s *state) figures() map[string]*decimal.Decimal {
	return map[string]*decimal.Decimal{
		amountField: s.amount, money.BaseField: s.AmountBase, money.RateField: s.ExchangeRate, recurringField: s.MRR, annualField: s.ARR, contractField: s.TCV,
	}
}

func (d *details) place(values record.Values) {
	for key, number := range d.after.figures() {
		values[key] = cell(number)
	}
	values[contractStartField], values[contractEndField] = dayText(d.after.ContractStart), dayText(d.after.ContractEnd)
}

func columns(ctx context.Context, draft *record.Draft, _ []change.Field) map[string]any {
	d, creating := draft.Extra.(*details), draft.Mode == record.Creating
	filled := map[string]any{}
	before := d.before.figures()
	for key, number := range d.after.figures() {
		if creating || !equal(number, before[key]) {
			filled[key] = number
		}
	}
	if creating {
		filled["created_by"], filled["created_at"], filled["updated_at"] = records.Creator(ctx), d.now, d.now
		filled[renewalField] = d.after.RenewalOf
	}
	if creating || !sameMoment(d.before.closedAt, d.after.closedAt) {
		filled[closedField] = d.after.closedAt
	}
	if creating || !d.before.enteredAt.Equal(d.after.enteredAt) {
		filled[enteredField] = d.after.enteredAt
	}
	if creating || !reflect.DeepEqual(d.before.note, d.after.note) {
		filled[noteField] = d.after.note
	}
	return filled
}

func sameMoment(left, right *time.Time) bool {
	return left == right || left != nil && right != nil && left.Equal(*right)
}

func (d *details) store(ctx context.Context, tx *database.Tx, write *record.Write) error {
	creating := write.Mode == record.Creating
	if !creating && !equal(d.before.ExchangeRate, d.after.ExchangeRate) {
		provider, found, err := module.Provider[lines.Lines](ctx)
		if err != nil {
			return err
		}
		if found {
			if err := provider.SyncRate(ctx, tx, write.Record, d.after.ExchangeRate); err != nil {
				return err
			}
		}
	}
	if creating {
		write.Changes = inserted(write.Changes, renewalField, nil, optional(d.after.RenewalOf))
		write.Changes = inserted(write.Changes, noteField, nil, optional(d.after.note))
	} else {
		write.Changes = inserted(write.Changes, noteField, optional(d.before.note), optional(d.after.note))
	}
	return d.afterMoving(ctx, tx, write)
}

func optional(text *string) any {
	if text == nil {
		return nil
	}
	return *text
}

func isCustom(key string) bool { return strings.HasPrefix(key, fields.CustomPrefix+".") }

func inserted(changes []change.Field, key string, before, after any) []change.Field {
	if before == after {
		return changes
	}
	place := slices.IndexFunc(changes, func(known change.Field) bool { return known.Field > key || isCustom(known.Field) })
	if place < 0 {
		place = len(changes)
	}
	return slices.Insert(changes, place, change.Field{Field: key, Old: before, New: after})
}
