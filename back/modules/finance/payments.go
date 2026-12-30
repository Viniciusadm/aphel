package finance

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/database"
	"aphel/fault"
	"aphel/period"
	"aphel/query"
	"aphel/records"
	"aphel/tenant"
	"aphel/text"
)

const (
	codeEntryMissing   = "finance_entry_not_found"
	codeEntryClosed    = "finance_entry_closed"
	codeInvalidPayment = "finance_invalid_payment"

	eventReceived = "finance_entry.payment_received"
	eventPaid     = "finance_entry.paid"
	eventOverdue  = "finance_entry.overdue"
	eventCancel   = "finance_entry.cancelled"
	eventReverted = "finance_entry.payment_reverted"

	otherMethod     = "other"
	longestName     = 255
	longestNotes    = 500
	longestExternal = 128
)

var methods = []string{"pix", "boleto", "transfer", "cash", "card", otherMethod}

func entryMissing() error {
	return fault.New(fault.NotFound, codeEntryMissing, "lançamento não encontrado")
}

type receipt struct {
	amount     float64
	paidOn     *clock.Day
	accountID  *string
	method     string
	notes      *string
	externalID *string
}

type standing struct {
	EntryID   string   `json:"entry_id"`
	Paid      *float64 `json:"paid_amount,omitempty"`
	Status    string   `json:"status,omitempty"`
	Duplicate bool     `json:"duplicate,omitempty"`
}

func (e *entry) standing() *standing {
	return &standing{EntryID: e.ID, Paid: new(e.Paid.InexactFloat64()), Status: e.Status}
}

func (e *entry) left() decimal.Decimal { return e.Amount.Sub(e.Paid) }

func (e *entry) described(more map[string]any) map[string]any {
	told := map[string]any{
		"entry_id": e.ID, "name": e.Name, "direction": e.Direction, "company_id": e.CompanyID, "person_id": e.PersonID, "amount": e.Amount.InexactFloat64(),
		"due_on": e.DueOn, "record_type": nil, "record_id": nil,
	}
	switch {
	case e.CompanyID != nil:
		told["record_type"], told["record_id"] = crm.Company, e.CompanyID
	case e.PersonID != nil:
		told["record_type"], told["record_id"] = crm.Contact, e.PersonID
	}
	for key, value := range more {
		told[key] = value
	}
	return told
}

func (e *entry) announce(ctx context.Context, tx *database.Tx, event string, more map[string]any) error {
	return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: entryType, ID: e.ID}, Type: event, Payload: e.described(more)})
}

func today(ctx context.Context) (clock.Day, error) {
	zone, err := query.Zone(ctx)
	if err != nil {
		return clock.Day{}, err
	}
	return clock.Day{Time: period.LocalDay(clock.Now(), zone)}, nil
}

func (e *entry) standsAt(sum decimal.Decimal, day clock.Day) (overdue bool) {
	e.Paid = sum
	switch {
	case sum.GreaterThanOrEqual(e.Amount):
		e.Status = paid
	case sum.IsPositive():
		e.Status = partial
	default:
		e.Status = open
	}
	return e.Status != paid && e.DueOn.Before(day.Time)
}

func (e *entry) refresh(ctx context.Context, tx *database.Tx, day clock.Day) error {
	sum, err := paidTotal(ctx, tx, e.ID)
	if err != nil {
		return err
	}
	overdue := e.standsAt(sum.total, day)
	if e.Status != paid {
		sum.last = nil
	}
	return e.settle(ctx, tx, sum.last, overdue)
}

func changing(ctx context.Context, act func(tx *database.Tx, day clock.Day) error) error {
	if err := access.Require(ctx, manage); err != nil {
		return err
	}
	day, err := today(ctx)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return act(tx, day) })
}

func (e *entry) accepts(amount decimal.Decimal) error {
	if e.Status == paid || e.Status == cancelled {
		return fault.New(fault.Conflict, codeEntryClosed, "este lançamento já está pago ou cancelado")
	}
	if amount.GreaterThan(e.left()) {
		return fault.New(fault.Validation, codeInvalidPayment, fmt.Sprintf("o valor passa do saldo em aberto (%s)", e.left().StringFixed(2)))
	}
	return nil
}

func receive(ctx context.Context, entryID string, received receipt) (result *standing, err error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	if math.IsNaN(received.amount) || math.IsInf(received.amount, 0) || received.amount <= 0 || !slices.Contains(methods, received.method) {
		return nil, fault.New(fault.Validation, codeInvalidPayment, "informe um valor maior que zero e a forma de pagamento")
	}
	amount := decimal.NewFromFloat(received.amount).Round(2)
	return result, changing(ctx, func(tx *database.Tx, day clock.Day) error {
		charged, err := entryForUpdate(ctx, tx, entryID)
		if err != nil {
			return err
		}
		if received.externalID != nil {
			if known, err := paymentExists(ctx, tx, entryID, *received.externalID); err != nil || known {
				result = &standing{EntryID: entryID, Duplicate: true}
				return err
			}
		}
		if err := charged.accepts(amount); err != nil {
			return err
		}
		if received.paidOn == nil {
			received.paidOn = &day
		}
		err = paymentRows.Insert(ctx, tx, &payment{
			ID: clock.NewID(), Name: text.Cut(charged.Name+" · "+amount.StringFixed(2), longestName), EntryID: entryID, Amount: amount, PaidOn: *received.paidOn,
			AccountID: received.accountID, Method: received.method, ExternalID: received.externalID, Notes: received.notes, CreatedBy: records.Creator(ctx),
		})
		if err != nil {
			return err
		}
		if err := charged.refresh(ctx, tx, day); err != nil {
			return err
		}
		result = charged.standing()
		told := map[string]any{
			"payment":     map[string]any{"amount": amount.InexactFloat64(), "paid_on": received.paidOn, "method": received.method},
			"paid_amount": result.Paid, "status": result.Status,
		}
		if err := charged.announce(ctx, tx, eventReceived, told); err != nil || charged.Status != paid {
			return err
		}
		return charged.announce(ctx, tx, eventPaid, told)
	})
}

func undo(ctx context.Context, written string) (result *standing, err error) {
	id, err := identified(written)
	if err != nil {
		return nil, err
	}
	return result, changing(ctx, func(tx *database.Tx, day clock.Day) error {
		entryID, err := removePayment(ctx, tx, id)
		if err != nil {
			return err
		}
		if entryID == "" {
			return fault.New(fault.NotFound, "finance_payment_not_found", "pagamento não encontrado")
		}
		paidFor, err := entryForUpdate(ctx, tx, entryID)
		if err != nil {
			return err
		}
		if err := paidFor.refresh(ctx, tx, day); err != nil {
			return err
		}
		result = paidFor.standing()
		return paidFor.announce(ctx, tx, eventReverted, map[string]any{"payment_id": id, "paid_amount": result.Paid})
	})
}

func cancel(ctx context.Context, written string) (*standing, error) {
	id, err := identified(written)
	if err != nil {
		return nil, err
	}
	return &standing{EntryID: id, Status: cancelled}, changing(ctx, func(tx *database.Tx, _ clock.Day) error {
		found, err := entryForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if found.Status == cancelled || found.Paid.IsPositive() {
			return fault.New(fault.Conflict, codeEntryClosed, "só é possível cancelar lançamentos sem pagamento; estorne os pagamentos antes")
		}
		if err := found.cancel(ctx, tx); err != nil {
			return err
		}
		return found.announce(ctx, tx, eventCancel, nil)
	})
}

func identified(written string) (string, error) {
	id, valid := clock.ParseID(written)
	if !valid {
		return "", fault.New(fault.NotFound, codeEntryMissing, "não encontrado")
	}
	return id, nil
}

func flagOverdue(ctx context.Context) (count int, err error) {
	return count, changing(ctx, func(tx *database.Tx, day clock.Day) error {
		late, err := newlyOverdue(ctx, tx, day)
		if err != nil || len(late) == 0 {
			return err
		}
		if err := markOverdue(ctx, tx, late); err != nil {
			return err
		}
		count = len(late)
		for index := range late {
			one := &late[index]
			told := map[string]any{"open_amount": one.left().InexactFloat64(), "days_late": int(day.Sub(one.DueOn.Time) / (24 * time.Hour))}
			if err := one.announce(ctx, tx, eventOverdue, told); err != nil {
				return err
			}
		}
		return nil
	})
}
