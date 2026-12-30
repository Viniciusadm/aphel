package quotes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/clock"
	lines "aphel/contracts/line_items"
	"aphel/fault"
	"aphel/fields"
	"aphel/native"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	longestTitle = 255
	longestText  = 20_000
	mustBeMoney  = "must be a non-negative number with at most 2 decimal places"
	mustBeKind   = "must be none, percent or amount"
	mustBeID     = "must be a valid id"
)

type itemRequest struct {
	ProductID     *string         `json:"product_id"`
	Name          *string         `json:"name"`
	Description   *string         `json:"description"`
	Unit          *string         `json:"unit"`
	Quantity      any             `json:"quantity,default"`
	UnitPrice     any             `json:"unit_price,default"`
	DiscountKind  *lines.Discount `json:"discount_type"`
	DiscountValue any             `json:"discount_value,default"`
	TaxPercent    any             `json:"tax_percent,default"`
	Recurrence    *string         `json:"recurrence"`
	TermMonths    any             `json:"term_months,default"`
}

type request struct {
	DealID        *string                          `json:"deal_id"`
	FromLines     *bool                            `json:"from_line_items"`
	Title         payload.Optional[string]         `json:"title"`
	OwnerID       payload.Optional[string]         `json:"owner_id"`
	ListID        payload.Optional[string]         `json:"price_list_id"`
	ValidUntil    payload.Optional[string]         `json:"valid_until"`
	Terms         payload.Optional[string]         `json:"terms"`
	Notes         payload.Optional[string]         `json:"notes"`
	DiscountKind  payload.Optional[lines.Discount] `json:"discount_type"`
	DiscountValue payload.Optional[any]            `json:"discount_value"`
	Items         *[]itemRequest                   `json:"items"`
	Reprice       *bool                            `json:"reprice"`
	Custom        *record.Values                   `json:"custom_fields"`
	Contributed   payload.Rest
}

func (r *request) Input(owner *record.Entity) *records.Input {
	input := native.InputOf(owner, r, r.Custom, r.Contributed)
	for _, key := range []string{"price_list_id", termsField, notesField, "discount_type", "discount_value"} {
		delete(input.Values, key)
	}
	input.Extra = &work{asked: r}
	return input
}

func readBody(owner *record.Entity, written json.RawMessage) (*records.Input, error) {
	return native.Body[request](owner, written)
}

func chosen(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}

func bounded(problems *fault.Problems, path string, written *string, longest int) *string {
	text := chosen(written)
	switch {
	case text == "":
		return nil
	case utf8.RuneCountInString(text) > longest:
		problems.Check(path, fmt.Sprintf("must have at most %d characters", longest))
		return nil
	}
	return &text
}

type revision struct {
	*quote
	base     *quote
	today    clock.Day
	problems *fault.Problems
}

func (v *revision) apply(ctx context.Context, asked *request) error {
	if asked.Title.Set {
		if chosen(asked.Title.Value) == "" {
			v.problems.Check(titleField, "is required")
		}
		if title := bounded(v.problems, titleField, asked.Title.Value, longestTitle); title != nil {
			v.Title = *title
		}
	}
	if asked.OwnerID.Set {
		if err := v.assign(ctx, chosen(asked.OwnerID.Value)); err != nil {
			return err
		}
	}
	if asked.ListID.Set {
		if err := v.pickList(ctx, chosen(asked.ListID.Value)); err != nil {
			return err
		}
	}
	if asked.ValidUntil.Set {
		v.expire(chosen(asked.ValidUntil.Value))
	}
	if asked.Terms.Set {
		v.Terms = bounded(v.problems, termsField, asked.Terms.Value, longestText)
	}
	if asked.Notes.Set {
		v.Notes = bounded(v.problems, notesField, asked.Notes.Value, longestText)
	}
	v.discount(asked)
	return nil
}

func (v *revision) assign(ctx context.Context, owner string) error {
	if owner == "" {
		v.OwnerID = nil
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	found, err := fields.Existing(ctx, db, "user", []string{owner})
	if err == nil && len(found) == 0 {
		v.problems.Check(ownerField, "user was not found")
	}
	if len(found) > 0 {
		v.OwnerID = &found[0]
	}
	return err
}

func (v *revision) pickList(ctx context.Context, written string) error {
	if written == "" {
		v.ListID = nil
		return nil
	}
	id, valid := clock.ParseID(written)
	if !valid {
		v.problems.Check("price_list_id", mustBeID)
		return nil
	}
	found, err := findList(ctx, id)
	switch {
	case err != nil:
		return err
	case found == nil:
		refused := fault.From(fault.Field("the price list was not found", "price_list_id", "was not found"))
		refused.Code = "quote_price_list_not_found"
		return refused
	case found.Currency != v.Currency:
		v.problems.Check("price_list_id", fmt.Sprintf("the price list uses %s but the quote uses %s", found.Currency, v.Currency))
	default:
		v.ListID = &found.ID
	}
	return nil
}

func (v *revision) expire(written string) {
	if written == "" {
		v.ValidUntil = nil
		return
	}
	var day clock.Day
	if day.Accept(written) != nil {
		v.problems.Check(validField, "must be a date (YYYY-MM-DD)")
		return
	}
	kept := v.base.ValidUntil != nil && v.base.ValidUntil.Equal(day.Time)
	if !kept && day.Before(v.today.Time) {
		v.problems.Check(validField, "must not be in the past")
		return
	}
	v.ValidUntil = &day
}

func (v *revision) discount(asked *request) {
	if asked.DiscountKind.Set {
		v.DiscountKind = lines.NoDiscount
		if asked.DiscountKind.Value != nil {
			v.DiscountKind = *asked.DiscountKind.Value
		}
	}
	if asked.DiscountValue.Set {
		v.DiscountValue = decimal.Zero
		var written any
		if asked.DiscountValue.Value != nil {
			written = *asked.DiscountValue.Value
		}
		if text := lines.InputText(written); text != "" {
			value, valid := lines.ParseMoney(text)
			if !valid {
				v.problems.Check("discount_value", mustBeMoney)
				value = v.base.DiscountValue
			}
			v.DiscountValue = value
		}
	}
	if v.DiscountKind == lines.NoDiscount {
		v.DiscountValue = decimal.Zero
	}
	if v.DiscountKind == lines.Percent && v.DiscountValue.GreaterThan(hundred) {
		v.problems.Check("discount_value", percentProblem)
	}
}
