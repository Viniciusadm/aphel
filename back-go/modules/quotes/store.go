package quotes

import (
	"context"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/database"
	"aphel/organization"
	"aphel/record"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

type version struct {
	ID        string
	Number    int64
	Version   int64
	Status    status
	Total     decimal.Decimal
	Current   bool
	CreatedAt clock.Moment
}

func transaction(ctx context.Context, work func(context.Context, *database.Tx) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, work)
}

func find(ctx context.Context, permission access.Permission, written string) (*quote, error) {
	found, err := reachable(ctx, permission, func(s *database.Statement) error {
		id, valid := clock.ParseID(written)
		if !valid {
			return missing()
		}
		s.Add(" AND id = ?", id)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, missing()
	}
	return &found[0], nil
}

func reachable(ctx context.Context, permission access.Permission, narrow func(*database.Statement) error) ([]quote, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	visible, err := scope.Visible(permission)
	if err != nil {
		return nil, err
	}
	rest := database.NewStatement("WHERE ")
	entity.Live(rest, scope, visible, quotesTable)
	if err := narrow(rest); err != nil {
		return nil, err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return quotes.Where(ctx, db, rest)
}

func ofDeal(ctx context.Context, id string) ([]quote, error) {
	return reachable(ctx, crm.ReadQuotes, func(s *database.Statement) error {
		s.Add(" AND is_current = TRUE AND deal_id = ? ORDER BY number DESC LIMIT 200", id)
		return nil
	})
}

func only(ctx context.Context, q database.Querier, rest string, arguments ...any) (*quote, error) {
	found, err := quotes.First(ctx, q, "WHERE deleted_at IS NULL AND "+rest, arguments...)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}

func lock(ctx context.Context, tx *database.Tx, id string) (*quote, error) {
	return only(ctx, tx, "id = ? FOR UPDATE", id)
}

func anyQuote(ctx context.Context, column, value string) (*quote, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return only(ctx, db, database.Quote(column)+" = ?", value)
}

func itemsOf(ctx context.Context, q database.Querier, ids ...string) ([]item, error) {
	return items.Where(ctx, q, database.NewStatement("WHERE quote_id IN ").AddList(ids).Add(" ORDER BY position, created_at"))
}

func readItems(ctx context.Context, ids ...string) ([]item, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return itemsOf(ctx, db, ids...)
}

func versionsOf(ctx context.Context, q database.Querier, locking string, numbers ...int64) ([]version, error) {
	return database.All(ctx, q, func(row database.Row) (found version, err error) {
		return found, row.Scan(&found.ID, &found.Number, &found.Version, &found.Status, &found.Total, &found.Current, &found.CreatedAt)
	}, "SELECT id, number, version, status, total, is_current, created_at FROM quotes WHERE number IN ("+database.Marks(len(numbers))+") AND deleted_at IS NULL ORDER BY version DESC "+locking,
		database.Arguments(numbers)...)
}

func readVersions(ctx context.Context, numbers ...int64) ([]version, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return versionsOf(ctx, db, "", numbers...)
}

func nextNumber(ctx context.Context, tx *database.Tx) (int64, error) {
	if _, err := database.Exec(ctx, tx, "INSERT INTO quote_counters (id, last_number) VALUES (1, LAST_INSERT_ID(1)) "+
		"ON DUPLICATE KEY UPDATE last_number = LAST_INSERT_ID(last_number + 1), updated_at = CURRENT_TIMESTAMP(6)"); err != nil {
		return 0, err
	}
	number, err := database.First(ctx, tx, database.Value[int64], "SELECT LAST_INSERT_ID()")
	if err != nil {
		return 0, err
	}
	return *number, nil
}

func replaceItems(ctx context.Context, tx *database.Tx, owner *quote, rows []item) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM quote_items WHERE quote_id = ?", owner.ID); err != nil {
		return err
	}
	for index := range rows {
		rows[index].ID, rows[index].QuoteID, rows[index].Position = clock.NewID(), owner.ID, index
		items.Touch(&rows[index], owner.UpdatedAt.Time, true)
	}
	return items.InsertAll(ctx, tx, rows)
}

func retire(ctx context.Context, tx *database.Tx, number int64) error {
	_, err := database.Exec(ctx, tx, "UPDATE quotes SET is_current = FALSE, updated_at = ? WHERE number = ? AND is_current = TRUE AND deleted_at IS NULL", clock.Now(), number)
	return err
}

func closeLinks(ctx context.Context, tx *database.Tx, number int64) error {
	_, err := database.Exec(ctx, tx, "UPDATE quotes SET public_key = NULL WHERE number = ? AND deleted_at IS NULL", number)
	return err
}

func overdue(ctx context.Context, today clock.Day) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT id FROM quotes WHERE status = 'sent' AND deleted_at IS NULL AND valid_until IS NOT NULL AND valid_until < ? LIMIT 500", today)
}

type person struct {
	name, email string
}

func ownerOf(ctx context.Context, id *string) (*person, error) {
	if id == nil {
		return nil, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, func(row database.Row) (found person, err error) {
		return found, row.Scan(&found.name, &found.email)
	}, "SELECT display_name, email FROM users WHERE id = ?", *id)
}

func zoneOf(profile *organization.Profile) *time.Location {
	if zone, known := clock.Zone(profile.Timezone); known {
		return zone
	}
	zone, _ := clock.Zone("America/Sao_Paulo")
	return zone
}

func today(ctx context.Context) (clock.Day, error) {
	profile, err := organization.Find(ctx)
	if err != nil {
		return clock.Day{}, err
	}
	return clock.DayOf(clock.Now().In(zoneOf(profile))), nil
}

var purging = map[string]string{
	crm.Deal:    "DELETE FROM quotes WHERE deal_id = ?",
	crm.Contact: "UPDATE quotes SET contact_id = NULL WHERE contact_id = ?",
	crm.Company: "UPDATE quotes SET company_id = NULL WHERE company_id = ?",
	crm.Product: "UPDATE quote_items SET product_id = NULL WHERE product_id = ?",
}

var purged = &record.Hooks{
	Types: []string{crm.Deal, crm.Contact, crm.Company, crm.Product},
	Purged: func(ctx context.Context, tx *database.Tx, owner *record.Entity, subject change.Ref) error {
		_, err := database.Exec(ctx, tx, purging[owner.Type], subject.ID)
		return err
	},
}
