package line_items

import (
	"context"
	"time"

	"aphel/change"
	lines "aphel/contracts/line_items"
	"aphel/database"

	"github.com/shopspring/decimal"
)

const (
	columns = "id, record_type, record_id, product_id, name, unit, quantity, unit_price, discount_type, discount_value, tax_percent, " +
		"recurrence, term_months, total, amount_base, exchange_rate, position, created_by, created_at, updated_at"
	ofRecord = " FROM line_items WHERE record_type = ? AND record_id = ?"
)

func scanItem(row database.Row) (item lines.Item, err error) {
	line := &item.Line
	return item, row.Scan(&item.ID, &item.Record.Type, &item.Record.ID, &line.ProductID, &line.Name, &line.Unit, &line.Quantity, &line.UnitPrice,
		&line.DiscountKind, &line.DiscountValue, &line.TaxPercent, &line.Recurrence, &line.TermMonths, &item.Total, &item.AmountBase, &item.Rate,
		&item.Position, &item.CreatedBy, &item.CreatedAt, &item.UpdatedAt)
}

func itemsOf(ctx context.Context, q database.Querier, subject change.Ref) ([]lines.Item, error) {
	return database.All(ctx, q, scanItem, "SELECT "+columns+ofRecord+" ORDER BY position, id", subject.Type, subject.ID)
}

func itemOf(ctx context.Context, q database.Querier, subject change.Ref, id string) (*lines.Item, error) {
	return database.First(ctx, q, scanItem, "SELECT "+columns+ofRecord+" AND id = ?", subject.Type, subject.ID, id)
}

func insertItems(ctx context.Context, tx *database.Tx, items []lines.Item) error {
	if len(items) == 0 {
		return nil
	}
	s := database.NewStatement("INSERT INTO line_items (" + columns + ") VALUES")
	for index := range items {
		item := &items[index]
		line := &item.Line
		if index > 0 {
			s.Add(",")
		}
		s.Add(" (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", item.ID, item.Record.Type, item.Record.ID, line.ProductID, line.Name, line.Unit, line.Quantity, line.UnitPrice,
			line.DiscountKind, line.DiscountValue, line.TaxPercent, line.Recurrence, line.TermMonths, item.Total, item.AmountBase, item.Rate,
			item.Position, item.CreatedBy, item.CreatedAt, item.UpdatedAt)
	}
	_, err := database.Run(ctx, tx, s)
	return err
}

func updateItem(ctx context.Context, tx *database.Tx, item *lines.Item) error {
	line := &item.Line
	_, err := database.Exec(ctx, tx, "UPDATE line_items SET product_id = ?, name = ?, unit = ?, quantity = ?, unit_price = ?, discount_type = ?, discount_value = ?, "+
		"tax_percent = ?, recurrence = ?, term_months = ?, total = ?, amount_base = ?, exchange_rate = ?, updated_at = ? WHERE record_type = ? AND record_id = ? AND id = ?",
		line.ProductID, line.Name, line.Unit, line.Quantity, line.UnitPrice, line.DiscountKind, line.DiscountValue,
		line.TaxPercent, line.Recurrence, line.TermMonths, item.Total, item.AmountBase, item.Rate, item.UpdatedAt, item.Record.Type, item.Record.ID, item.ID)
	return err
}

func deleteItem(ctx context.Context, tx *database.Tx, item *lines.Item) error {
	_, err := database.Exec(ctx, tx, "DELETE"+ofRecord+" AND id = ?", item.Record.Type, item.Record.ID, item.ID)
	return err
}

func deleteItems(ctx context.Context, tx *database.Tx, subject change.Ref) error {
	_, err := database.Exec(ctx, tx, "DELETE"+ofRecord, subject.Type, subject.ID)
	return err
}

func placeItems(ctx context.Context, tx *database.Tx, subject change.Ref, ids []string, at time.Time) error {
	s := database.NewStatement("UPDATE line_items SET position = FIELD(id")
	for _, id := range ids {
		s.Add(", ?", id)
	}
	_, err := database.Run(ctx, tx, s.Add(") - 1, updated_at = ? WHERE record_type = ? AND record_id = ?", at, subject.Type, subject.ID))
	return err
}

func hasItems(ctx context.Context, q database.Querier, subject change.Ref) (bool, error) {
	found, err := database.First(ctx, q, database.Value[string], "SELECT id"+ofRecord+" LIMIT 1", subject.Type, subject.ID)
	return found != nil, err
}

func saveMode(ctx context.Context, tx *database.Tx, mode lines.AmountMode) error {
	_, err := database.Exec(ctx, tx, "UPDATE installed_modules SET settings = JSON_SET(COALESCE(settings, JSON_OBJECT()), '$.amount_mode', ?) WHERE module_key = ?", mode, lines.Key)
	return err
}

func syncRate(ctx context.Context, tx *database.Tx, subject change.Ref, rate *decimal.Decimal) error {
	_, err := database.Exec(ctx, tx, "UPDATE line_items SET exchange_rate = ?, amount_base = ROUND(total * ?, 2) WHERE record_type = ? AND record_id = ? "+
		"AND NOT (exchange_rate <=> ? AND amount_base <=> ROUND(total * ?, 2))", rate, rate, subject.Type, subject.ID, rate, rate)
	return err
}

func rebase(ctx context.Context, tx *database.Tx, subject change.Ref, factor decimal.Decimal) error {
	_, err := database.Exec(ctx, tx, "UPDATE line_items SET amount_base = ROUND(amount_base * ?, 2), exchange_rate = ROUND(exchange_rate * ?, 10) "+
		"WHERE record_type = ? AND record_id = ? AND amount_base IS NOT NULL", factor, factor, subject.Type, subject.ID)
	return err
}
