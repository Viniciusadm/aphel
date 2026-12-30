package finance

import (
	"context"

	"github.com/shopspring/decimal"

	"aphel/clock"
	"aphel/database"
	"aphel/table"
	"aphel/tenant"
)

type entry struct {
	ID        string          `db:"id,key"`
	Name      string          `db:"name"`
	Direction string          `db:"direction"`
	CompanyID *string         `db:"company_id"`
	PersonID  *string         `db:"person_id"`
	Amount    decimal.Decimal `db:"amount"`
	Paid      decimal.Decimal `db:"paid_amount"`
	DueOn     clock.Day       `db:"due_on"`
	Status    string          `db:"status"`
}

type payment struct {
	ID         string          `db:"id,key"`
	Name       string          `db:"name"`
	EntryID    string          `db:"entry_id"`
	Amount     decimal.Decimal `db:"amount"`
	PaidOn     clock.Day       `db:"paid_on"`
	AccountID  *string         `db:"account_id"`
	Method     string          `db:"method"`
	ExternalID *string         `db:"external_id"`
	Notes      *string         `db:"notes"`
	CreatedBy  *string         `db:"created_by"`
}

type plan struct {
	ID          string  `db:"id,key"`
	Name        string  `db:"name"`
	CategoryID  *string `db:"category_id"`
	AccountID   *string `db:"account_id"`
	AmountField string  `db:"amount_field"`
	DayField    *string `db:"day_field"`
	DefaultDay  int64   `db:"default_day"`
	DaysAhead   int64   `db:"days_ahead"`
}

type customerEntry struct {
	ID         string    `json:"id" db:"id,key"`
	Name       string    `json:"name" db:"name"`
	Amount     float64   `json:"amount" db:"amount"`
	Paid       float64   `json:"paid_amount" db:"paid_amount"`
	DueOn      clock.Day `json:"due_on" db:"due_on"`
	Status     string    `json:"status" db:"status"`
	Overdue    bool      `json:"overdue" db:"overdue"`
	ChargeURL  *string   `json:"charge_url" db:"charge_url"`
	ChargeCode *string   `json:"charge_code" db:"charge_code"`
}

type monthTotals struct {
	month, direction           string
	expected, settled, overdue float64
}

type billed struct{ plan, company, month string }

var (
	entryRows    = table.New[entry](entriesTable)
	paymentRows  = table.New[payment](paymentsTable)
	planRows     = table.New[plan](plansTable)
	customerRows = table.New[customerEntry](entriesTable)
)

func entryForUpdate(ctx context.Context, tx *database.Tx, id string) (*entry, error) {
	found, err := entryRows.First(ctx, tx, "WHERE id = ? FOR UPDATE", id)
	if err == nil && found == nil {
		err = entryMissing()
	}
	return found, err
}

func entryByCharge(ctx context.Context, provider, reference string) (string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return "", err
	}
	id, err := database.First(ctx, db, database.Value[string], "SELECT id FROM finance_entries WHERE charge_provider = ? AND charge_reference = ?", provider, reference)
	if err == nil && id == nil {
		err = entryMissing()
	}
	if err != nil {
		return "", err
	}
	return *id, nil
}

func paymentExists(ctx context.Context, tx *database.Tx, entryID, external string) (bool, error) {
	id, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM finance_payments WHERE entry_id = ? AND external_id = ?", entryID, external)
	return id != nil, err
}

func removePayment(ctx context.Context, tx *database.Tx, id string) (string, error) {
	found, err := database.First(ctx, tx, database.Value[string], "SELECT entry_id FROM finance_payments WHERE id = ? FOR UPDATE", id)
	if err != nil || found == nil {
		return "", err
	}
	_, err = database.Exec(ctx, tx, "DELETE FROM finance_payments WHERE id = ?", id)
	return *found, err
}

type settled struct {
	total decimal.Decimal
	last  *clock.Day
}

func paidTotal(ctx context.Context, tx *database.Tx, entryID string) (*settled, error) {
	return database.First(ctx, tx, func(row database.Row) (found settled, err error) {
		return found, row.Scan(&found.total, &found.last)
	}, "SELECT COALESCE(SUM(amount), 0), MAX(paid_on) FROM finance_payments WHERE entry_id = ?", entryID)
}

func (e *entry) settle(ctx context.Context, tx *database.Tx, paidOn *clock.Day, overdue bool) error {
	_, err := database.Exec(ctx, tx, "UPDATE finance_entries SET paid_amount = ?, status = ?, paid_on = ?, overdue = ?, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?",
		e.Paid, e.Status, paidOn, overdue, e.ID)
	return err
}

func (e *entry) cancel(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, "UPDATE finance_entries SET status = ?, overdue = 0, updated_at = CURRENT_TIMESTAMP(6) WHERE id = ?", cancelled, e.ID)
	return err
}

func (c *charge) save(ctx context.Context) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, db, `UPDATE finance_entries SET charge_provider = ?, charge_reference = ?, charge_url = ?, charge_code = ?, updated_at = CURRENT_TIMESTAMP(6)
WHERE id = ?`, c.Provider, c.Reference, c.URL, c.Code, c.EntryID)
	return err
}

func newlyOverdue(ctx context.Context, tx *database.Tx, today clock.Day) ([]entry, error) {
	return entryRows.Select(ctx, tx, "WHERE status IN ('open', 'partial') AND overdue = 0 AND due_on < ? ORDER BY due_on LIMIT 1000 FOR UPDATE", today)
}

func markOverdue(ctx context.Context, tx *database.Tx, late []entry) error {
	ids := make([]string, len(late))
	for index := range late {
		ids[index] = late[index].ID
	}
	statement := database.NewStatement("UPDATE finance_entries SET overdue = 1 WHERE id IN ").AddList(ids)
	_, err := database.Run(ctx, tx, statement)
	return err
}

func activePlans(ctx context.Context) ([]plan, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return planRows.Select(ctx, db, "WHERE is_active = 1")
}

func (p *plan) save(ctx context.Context, tx *database.Tx) error {
	_, err := database.Exec(ctx, tx, `INSERT INTO finance_plans (id, name, category_id, account_id, amount_field, day_field, default_day, days_ahead)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON DUPLICATE KEY UPDATE amount_field = VALUES(amount_field), day_field = VALUES(day_field),
default_day = VALUES(default_day), days_ahead = VALUES(days_ahead)`,
		p.ID, p.Name, p.CategoryID, p.AccountID, p.AmountField, p.DayField, p.DefaultDay, p.DaysAhead)
	return err
}

func billedSince(ctx context.Context, month clock.Day) (map[billed]bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := database.All(ctx, db, func(row database.Row) (found billed, err error) {
		return found, row.Scan(&found.plan, &found.company, &found.month)
	}, `SELECT plan_id, company_id, DATE_FORMAT(competence, '%Y-%m-%d') FROM finance_entries
WHERE plan_id IS NOT NULL AND company_id IS NOT NULL AND competence >= ?`, month)
	known := make(map[billed]bool, len(rows))
	for _, one := range rows {
		known[one] = true
	}
	return known, err
}

func totals(ctx context.Context, from, to clock.Day, company string) ([]monthTotals, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	wanted := database.NewStatement(`SELECT DATE_FORMAT(due_on, '%Y-%m') AS month, direction, SUM(amount), SUM(paid_amount),
SUM(CASE WHEN overdue = 1 THEN amount - paid_amount ELSE 0 END) FROM finance_entries WHERE status <> 'cancelled' AND due_on BETWEEN ? AND ?`, from, to)
	if company != "" {
		wanted.Add(" AND company_id = ?", company)
	}
	return database.Select(ctx, db, func(row database.Row) (found monthTotals, err error) {
		return found, row.Scan(&found.month, &found.direction, &found.expected, &found.settled, &found.overdue)
	}, wanted.Add(" GROUP BY month, direction ORDER BY month, direction"))
}

func customerEntries(ctx context.Context, company string, since clock.Day) ([]customerEntry, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return customerRows.Select(ctx, db, `WHERE company_id = ? AND direction = 'in' AND status <> 'cancelled' AND (status IN ('open', 'partial') OR due_on >= ?)
ORDER BY due_on DESC LIMIT 60`, company, since)
}
