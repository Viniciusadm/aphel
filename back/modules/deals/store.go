package deals

import (
	"context"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/deals"
	"aphel/database"
	"aphel/fault"
	"aphel/records"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

type figures struct {
	state
	start, end *clock.Day
}

var beside = &records.Beside{
	Columns: "r.amount, r.amount_base, r.exchange_rate, r.mrr, r.arr, r.tcv, r.contract_start, r.contract_end, r.renewal_of_deal_id, r.lost_reason_note, r.closed_at, r.stage_entered_at, r.created_at, r.updated_at",
	New: func() (any, []any) {
		f := &figures{}
		return f, []any{
			&f.amount, &f.AmountBase, &f.ExchangeRate, &f.MRR, &f.ARR, &f.TCV, &f.start, &f.end, &f.RenewalOf, &f.note, &f.closedAt, &f.enteredAt, &f.createdAt, &f.updatedAt,
		}
	},
}

func stateIn(found any) state {
	known := found.(*figures)
	known.ContractStart, known.ContractEnd = timeOf(known.start), timeOf(known.end)
	return known.state
}

func timeOf(day *clock.Day) *time.Time {
	if day == nil {
		return nil
	}
	return &day.Time
}

type person struct {
	id, name string
	active   bool
}

type people []person

func (p people) shown(id string, inactive bool) any {
	for _, known := range p {
		if known.id == id && (known.active || inactive) {
			return map[string]any{"id": known.id, "display_name": known.name}
		}
	}
	return nil
}

func ownerNames(ctx context.Context, ids ...string) (people, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, func(row database.Row) (one person, err error) {
		return one, row.Scan(&one.id, &one.name, &one.active)
	}, database.NewStatement("SELECT id, display_name, status = 'active' FROM users WHERE id IN ").AddList(ids))
}

func touchActivity(ctx context.Context, id string, at time.Time) error {
	return run(ctx, "UPDATE deals SET last_activity_at = ?, updated_at = updated_at WHERE id = ? AND (last_activity_at IS NULL OR last_activity_at < ?)", at, id, at)
}

func run(ctx context.Context, statement string, arguments ...any) error {
	db, err := tenant.DB(ctx)
	if err == nil {
		_, err = database.Exec(ctx, db, statement, arguments...)
	}
	return err
}

func openCurrencies(ctx context.Context) ([]string, error) {
	return texts(ctx, "SELECT DISTINCT currency FROM deals WHERE status = 'open' AND deleted_at IS NULL")
}

func texts(ctx context.Context, statement string, arguments ...any) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], statement, arguments...)
}

func applyOpenRate(ctx context.Context, tx *database.Tx, currency string, rate *decimal.Decimal) error {
	_, err := database.Exec(ctx, tx, "UPDATE deals SET exchange_rate = ?, amount_base = ROUND(amount * ?, 2), updated_at = updated_at WHERE currency = ? AND status = 'open' AND deleted_at IS NULL "+
		"AND NOT (exchange_rate <=> ? AND amount_base <=> ROUND(amount * ?, 2))", rate, rate, currency, rate, rate)
	return err
}

func completedIDs(ctx context.Context) ([]string, error) {
	return texts(ctx, "SELECT id FROM deals WHERE status <> 'open' AND amount_base IS NOT NULL")
}

func rebaseCompleted(ctx context.Context, factor decimal.Decimal) error {
	return run(ctx, "UPDATE deals SET amount_base = ROUND(amount_base * ?, 2), exchange_rate = ROUND(exchange_rate * ?, 10), updated_at = updated_at WHERE status <> 'open' AND amount_base IS NOT NULL", factor, factor)
}

func recordInitialStage(ctx context.Context, id, stage string) error {
	return run(ctx, "INSERT INTO deal_stage_history (id, deal_id, stage_id, from_stage_id, entered_at, event_id) SELECT d.id, d.id, ?, NULL, d.created_at, NULL FROM deals d WHERE d.id = ? "+
		"ON DUPLICATE KEY UPDATE id = deal_stage_history.id", stage, id)
}

func recordTransition(ctx context.Context, event, id string, from *string, stage string, entered time.Time) error {
	return run(ctx, "INSERT INTO deal_stage_history (id, deal_id, stage_id, from_stage_id, entered_at, event_id) SELECT ?, d.id, ?, ?, ?, ? FROM deals d WHERE d.id = ? "+
		"ON DUPLICATE KEY UPDATE id = deal_stage_history.id", event, stage, from, entered, event, id)
}

func unlinkContact(ctx context.Context, tx *database.Tx, contact string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM deal_contacts WHERE contact_id = ?", contact)
	return err
}

func openDealsOf(ctx context.Context, contacts []string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, database.Value[string],
		database.NewStatement("SELECT id FROM deals WHERE status = 'open' AND deleted_at IS NULL AND archived_at IS NULL AND (contact_id IN ").AddList(contacts).
			Add(" OR id IN (SELECT deal_id FROM deal_contacts WHERE contact_id IN ").AddList(contacts).Add("))"))
}

type financials struct{}

func (financials) LockAmount(ctx context.Context, tx *database.Tx, id string) (*deals.LockedAmount, error) {
	return database.First(ctx, tx, func(row database.Row) (found deals.LockedAmount, err error) {
		return found, row.Scan(&found.Amount, &found.Currency)
	},
		"SELECT amount, currency FROM deals WHERE id = ? AND deleted_at IS NULL FOR UPDATE", id)
}

func (financials) SetAmount(ctx context.Context, tx *database.Tx, id string, amount decimal.Decimal, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE deals SET amount = ?, amount_base = ROUND(? * exchange_rate, 2), updated_at = ? WHERE id = ? AND deleted_at IS NULL", amount, amount, at, id)
	return err
}

func (financials) LockRevenue(ctx context.Context, tx *database.Tx, id string) (*deals.RevenueState, error) {
	var status string
	known, targets := beside.New()
	locked, err := database.First(ctx, tx, func(row database.Row) (bool, error) { return true, row.Scan(append(targets, &status)...) },
		"SELECT "+beside.Columns+", r.status FROM deals r WHERE r.id = ? AND r.deleted_at IS NULL FOR UPDATE", id)
	if err != nil || locked == nil {
		return nil, err
	}
	current := stateIn(known)
	found := &deals.RevenueState{Revenue: current.Revenue}
	if current.closedAt != nil && status == won {
		found.WonOn, err = localDay(ctx, *current.closedAt)
	}
	return found, err
}

func (financials) SaveRevenue(ctx context.Context, tx *database.Tx, id string, revenue *deals.Revenue, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE deals SET mrr = ?, arr = ?, tcv = ?, contract_start = ?, contract_end = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL",
		revenue.MRR, revenue.ARR, revenue.TCV, dayText(revenue.ContractStart), dayText(revenue.ContractEnd), at, id)
	return err
}

func (financials) OpenIDs(ctx context.Context, tx *database.Tx, currency string) ([]string, error) {
	return database.All(ctx, tx, database.Value[string], "SELECT id FROM deals WHERE currency = ? AND status = 'open' AND deleted_at IS NULL FOR UPDATE", currency)
}

type lifecycle struct{}

func (lifecycle) People(ctx context.Context, id string) ([]string, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if !scope.IsSystem() {
		return nil, fault.New(fault.Forbidden, "", "deal lifecycle maintenance requires system scope")
	}
	return texts(ctx, "SELECT contact_id FROM deals WHERE id = ? AND contact_id IS NOT NULL UNION SELECT contact_id FROM deal_contacts WHERE deal_id = ?", id, id)
}

func (lifecycle) Parties(ctx context.Context, id string) (*deals.Parties, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found deals.Parties, err error) {
		return found, row.Scan(&found.ContactID, &found.CompanyID)
	},
		"SELECT contact_id, company_id FROM deals WHERE id = ?", id)
}

func (lifecycle) Outcomes(ctx context.Context, recordType, id string) (found deals.Outcomes, err error) {
	column := partyColumn(recordType)
	if column == "" {
		return found, fault.New(fault.Validation, "", "unsupported deal party entity")
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return found, err
	}
	_, err = database.All(ctx, db, func(row database.Row) (none struct{}, err error) {
		var status string
		var total int
		if err := row.Scan(&status, &total); err != nil {
			return none, err
		}
		if place := map[string]*int{open: &found.Open, won: &found.Won, lost: &found.Lost}[status]; place != nil {
			*place += total
		}
		return none, nil
	}, "SELECT status, COUNT(*) FROM deals WHERE "+database.Quote(column)+" = ? AND deleted_at IS NULL GROUP BY status", id)
	return found, err
}

func moveReferences(ctx context.Context, tx *database.Tx, recordType, from, to string) (map[string]int64, error) {
	moved, statements := map[string]int64{}, []string{}
	switch recordType {
	case crm.Contact:
		statements = []string{"UPDATE deals SET contact_id = ? WHERE contact_id = ?", "UPDATE IGNORE deal_contacts SET contact_id = ? WHERE contact_id = ?"}
	case crm.Company:
		statements = []string{"UPDATE deals SET company_id = ? WHERE company_id = ?"}
	}
	for _, statement := range statements {
		changed, err := database.Exec(ctx, tx, statement, to, from)
		if err != nil {
			return nil, err
		}
		moved["deals"] += changed
	}
	if recordType != crm.Contact {
		return moved, nil
	}
	return moved, unlinkContact(ctx, tx, from)
}

func targetOf(ctx context.Context, id string) (*deals.RenewalTarget, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found deals.RenewalTarget, err error) {
		return found, row.Scan(&found.Title, &found.OwnerID)
	},
		"SELECT title, owner_id FROM deals WHERE id = ?", id)
}

func renewalOf(ctx context.Context, original string) (*deals.ExistingRenewal, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found deals.ExistingRenewal, err error) {
		return found, row.Scan(&found.DealID, &found.Deleted)
	},
		"SELECT id, deleted_at IS NOT NULL FROM deals WHERE renewal_of_deal_id = ?", original)
}

type renewalRow struct {
	deals.RenewalRow
	stage string
}

func renewalRows(ctx context.Context, ids []string) ([]renewalRow, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.Select(ctx, db, func(row database.Row) (found renewalRow, err error) {
		var end *clock.Day
		err = row.Scan(&found.ID, &found.Title, &found.Amount, &found.Currency, &found.stage, &end, &found.OwnerID, &found.OwnerName)
		found.ContractEnd = timeOf(end)
		return found, err
	}, database.NewStatement("SELECT d.id, d.title, d.amount, d.currency, d.stage_id, d.contract_end, d.owner_id, u.display_name FROM deals d LEFT JOIN users u ON u.id = d.owner_id WHERE d.id IN ").AddList(ids))
}
