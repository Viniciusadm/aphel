package pricing

import (
	"context"
	"slices"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	catalog "aphel/contracts/catalog_items"
	"aphel/contracts/organizations"
	"aphel/database"
	"aphel/record"
	"aphel/tenant"

	"github.com/shopspring/decimal"
)

const (
	listColumns = "l.id, l.`key`, l.name, l.description, l.currency, l.applies_to, l.segment_id, l.valid_from, l.valid_to, l.is_active, l.is_default, " +
		"l.created_by, l.created_at, l.updated_at, (SELECT COUNT(*) FROM price_list_items i WHERE i.price_list_id = l.id)"
	entriesAtOnce = 500
)

func (l *List) targets() []any {
	return []any{&l.ID, &l.Key, &l.Name, &l.Description, &l.Currency, &l.AppliesTo, &l.SegmentID, &l.ValidFrom, &l.ValidTo, &l.Active, &l.Default,
		&l.CreatedBy, &l.CreatedAt, &l.UpdatedAt, &l.Items}
}

func scanList(row database.Row) (list List, err error) {
	list.CompanyIDs = []string{}
	return list, row.Scan(list.targets()...)
}

type listFilter struct {
	currency string
	active   *bool
	search   string
}

func (f *listFilter) statement(selected string) *database.Statement {
	s := database.NewStatement("SELECT " + selected + " FROM price_lists l WHERE TRUE")
	if f.currency != "" {
		s.Add(" AND l.currency = ?", f.currency)
	}
	if f.active != nil {
		s.Add(" AND l.is_active = ?", *f.active)
	}
	if f.search != "" {
		pattern := database.Containing(f.search)
		s.Add(" AND (l.name LIKE ? OR l.`key` LIKE ?)", pattern, pattern)
	}
	return s
}

func readLists(ctx context.Context, s *database.Statement) ([]List, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	lists, err := database.Select(ctx, db, scanList, s)
	if err != nil {
		return nil, err
	}
	var named []string
	places := map[string]int{}
	for index := range lists {
		if lists[index].AppliesTo == SomeCompanies {
			named, places[lists[index].ID] = append(named, lists[index].ID), index
		}
	}
	if len(named) == 0 {
		return lists, nil
	}
	pairs, err := database.Select(ctx, db, func(row database.Row) (pair [2]string, err error) { return pair, row.Scan(&pair[0], &pair[1]) },
		database.NewStatement("SELECT price_list_id, company_id FROM price_list_companies WHERE price_list_id IN ").AddList(named).Add(" ORDER BY price_list_id, company_id"))
	for _, pair := range pairs {
		list := &lists[places[pair[0]]]
		list.CompanyIDs = append(list.CompanyIDs, pair[1])
	}
	return lists, err
}

func countLists(ctx context.Context, filter *listFilter) (int, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return 0, err
	}
	total, err := database.SelectFirst(ctx, db, database.Value[int], filter.statement("COUNT(*)"))
	if err != nil {
		return 0, err
	}
	return *total, nil
}

func pageOfLists(ctx context.Context, filter *listFilter, offset, limit int) ([]List, int, error) {
	total, err := countLists(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	lists, err := readLists(ctx, filter.statement(listColumns).Add(" ORDER BY l.is_default DESC, l.name, l.id LIMIT ? OFFSET ?", limit, offset))
	return lists, total, err
}

func openLists(ctx context.Context) ([]List, error) {
	return readLists(ctx, (&listFilter{}).statement(listColumns).Add(" AND l.applies_to = ? ORDER BY l.name, l.id", Everyone))
}

func listsByKey(ctx context.Context, keys []string) (map[string]*List, error) {
	known := map[string]*List{}
	if len(keys) == 0 {
		return known, nil
	}
	lists, err := readLists(ctx, (&listFilter{}).statement(listColumns).Add(" AND l.`key` IN ").AddList(keys))
	for index := range lists {
		known[lists[index].Key] = &lists[index]
	}
	return known, err
}

func findList(ctx context.Context, id string) (*List, error) {
	lists, err := readLists(ctx, (&listFilter{}).statement(listColumns).Add(" AND l.id = ?", id))
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	return &lists[0], nil
}

func keyTaken(ctx context.Context, key string) (bool, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return false, err
	}
	return database.Exists(ctx, db, "SELECT 1 FROM price_lists WHERE `key` = ?", key)
}

func keysLike(ctx context.Context, base string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT `key` FROM price_lists WHERE LEFT(`key`, ?) = ?", len(base), base)
}

func candidates(ctx context.Context, currency string, day clock.Day, company *string) ([]candidate, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (candidate, error) {
		found := candidate{List: &List{}}
		return found, row.Scan(append(found.targets(), &found.named)...)
	}, "SELECT "+listColumns+", EXISTS(SELECT 1 FROM price_list_companies c WHERE c.price_list_id = l.id AND c.company_id = ?) FROM price_lists l "+
		"WHERE l.is_active = TRUE AND l.currency = ? AND (l.valid_from IS NULL OR l.valid_from <= ?) AND (l.valid_to IS NULL OR l.valid_to >= ?) "+
		"ORDER BY l.created_at, l.id", company, currency, day, day)
}

func insertList(ctx context.Context, tx *database.Tx, l *List) error {
	_, err := database.Exec(ctx, tx, "INSERT INTO price_lists (id, `key`, name, description, currency, applies_to, segment_id, valid_from, valid_to, is_active, "+
		"is_default, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		l.ID, l.Key, l.Name, l.Description, l.Currency, l.AppliesTo, l.SegmentID, l.ValidFrom, l.ValidTo, l.Active, l.Default, l.CreatedBy, l.CreatedAt, l.UpdatedAt)
	return err
}

func changeList(ctx context.Context, tx *database.Tx, l *List) error {
	_, err := database.Exec(ctx, tx, "UPDATE price_lists SET `key` = ?, name = ?, description = ?, currency = ?, applies_to = ?, segment_id = ?, valid_from = ?, "+
		"valid_to = ?, is_active = ?, is_default = ?, updated_at = ? WHERE id = ?",
		l.Key, l.Name, l.Description, l.Currency, l.AppliesTo, l.SegmentID, l.ValidFrom, l.ValidTo, l.Active, l.Default, l.UpdatedAt, l.ID)
	return err
}

func clearDefault(ctx context.Context, tx *database.Tx, l *List) error {
	_, err := database.Exec(ctx, tx, "UPDATE price_lists SET is_default = FALSE WHERE currency = ? AND is_default = TRUE AND id <> ?", l.Currency, l.ID)
	return err
}

func deleteList(ctx context.Context, tx *database.Tx, id string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM price_lists WHERE id = ?", id)
	return err
}

func touchList(ctx context.Context, tx *database.Tx, id string, at time.Time) error {
	_, err := database.Exec(ctx, tx, "UPDATE price_lists SET updated_at = ? WHERE id = ?", at, id)
	return err
}

func placeCompanies(ctx context.Context, tx *database.Tx, l *List) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM price_list_companies WHERE price_list_id = ?", l.ID); err != nil || len(l.CompanyIDs) == 0 {
		return err
	}
	return insertRows(ctx, tx, "INSERT INTO price_list_companies (price_list_id, company_id) VALUES ", l.CompanyIDs, func(id string) []any { return []any{l.ID, id} })
}

func insertRows[T any](ctx context.Context, tx *database.Tx, statement string, rows []T, values func(T) []any) error {
	for batch := range slices.Chunk(rows, entriesAtOnce) {
		s := database.NewStatement(statement)
		for index, row := range batch {
			if index > 0 {
				s.Add(", ")
			}
			written := values(row)
			s.Add("("+database.Marks(len(written))+")", written...)
		}
		if _, err := database.Run(ctx, tx, s); err != nil {
			return err
		}
	}
	return nil
}

func entriesOf(ctx context.Context, list string, products []string) ([]entry, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	s := database.NewStatement("SELECT id, product_id, min_quantity, unit_price, position FROM price_list_items WHERE price_list_id = ?", list)
	if products != nil {
		s.Add(" AND product_id IN ").AddList(products)
	}
	return database.Select(ctx, db, func(row database.Row) (found entry, err error) {
		return found, row.Scan(&found.id, &found.productID, &found.minQuantity, &found.unitPrice, &found.position)
	}, s.Add(" ORDER BY position, product_id, min_quantity"))
}

func storeEntries(ctx context.Context, tx *database.Tx, list string, entries []entry) error {
	if _, err := database.Exec(ctx, tx, "DELETE FROM price_list_items WHERE price_list_id = ?", list); err != nil {
		return err
	}
	return insertRows(ctx, tx, "INSERT INTO price_list_items (id, price_list_id, product_id, min_quantity, unit_price, position) VALUES ", entries,
		func(known entry) []any {
			return []any{known.id, list, known.productID, known.minQuantity, known.unitPrice, known.position}
		})
}

func storedLimits(ctx context.Context) ([]Limit, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, func(row database.Row) (found Limit, err error) {
		var percent decimal.NullDecimal
		err = row.Scan(&found.RoleID, &found.RoleKey, &found.RoleName, &percent)
		if percent.Valid {
			found.Percent = new(percent.Decimal.String())
		}
		return found, err
	}, "SELECT r.id, r.`key`, r.name, l.max_discount_percent FROM roles r LEFT JOIN role_discount_limits l ON l.role_id = r.id ORDER BY r.is_system DESC, r.name, r.id")
}

func limitOf(ctx context.Context, user string) (*decimal.Decimal, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.First(ctx, db, database.Value[decimal.Decimal],
		"SELECT l.max_discount_percent FROM users u JOIN role_discount_limits l ON l.role_id = u.role_id WHERE u.id = ?", user)
}

func bundleOf(ctx context.Context, product string) (*bundle, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.First(ctx, db, func(row database.Row) (known bundle, err error) {
		known.productID = product
		return known, row.Scan(&known.pricing, &known.updatedAt)
	}, "SELECT pricing, updated_at FROM product_bundles WHERE product_id = ?", product)
	if err != nil || found == nil {
		return nil, err
	}
	found.components, err = database.All(ctx, db, func(row database.Row) (known component, err error) {
		return known, row.Scan(&known.productID, &known.quantity, &known.position)
	}, "SELECT component_product_id, quantity, position FROM product_bundle_components WHERE bundle_product_id = ? ORDER BY position, component_product_id", product)
	return found, err
}

func bundledAmong(ctx context.Context, components []component) (map[string]bool, error) {
	bundled := map[string]bool{}
	if len(components) == 0 {
		return bundled, nil
	}
	ids := make([]string, len(components))
	for index, known := range components {
		ids[index] = known.productID
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	found, err := database.Select(ctx, db, database.Value[string], database.NewStatement("SELECT product_id FROM product_bundles WHERE product_id IN ").AddList(ids))
	for _, id := range found {
		bundled[id] = true
	}
	return bundled, err
}

func bundlesWith(ctx context.Context, product string) ([]string, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	return database.All(ctx, db, database.Value[string], "SELECT DISTINCT bundle_product_id FROM product_bundle_components WHERE component_product_id = ?", product)
}

func storeBundle(ctx context.Context, tx *database.Tx, b *bundle, by string) error {
	if _, err := database.Exec(ctx, tx, "INSERT INTO product_bundles (product_id, pricing, updated_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE pricing = VALUES(pricing), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)",
		b.productID, b.pricing, by, b.updatedAt, b.updatedAt); err != nil {
		return err
	}
	if _, err := database.Exec(ctx, tx, "DELETE FROM product_bundle_components WHERE bundle_product_id = ?", b.productID); err != nil {
		return err
	}
	return insertRows(ctx, tx, "INSERT INTO product_bundle_components (bundle_product_id, component_product_id, quantity, position) VALUES ", b.components,
		func(known component) []any {
			return []any{b.productID, known.productID, known.quantity, known.position}
		})
}

func deleteBundle(ctx context.Context, tx *database.Tx, product string) error {
	_, err := database.Exec(ctx, tx, "DELETE FROM product_bundles WHERE product_id = ?", product)
	return err
}

func saveLimit(ctx context.Context, tx *database.Tx, limit *Limit, at time.Time) error {
	if limit.Percent == nil {
		_, err := database.Exec(ctx, tx, "DELETE FROM role_discount_limits WHERE role_id = ?", limit.RoleID)
		return err
	}
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	_, err = database.Exec(ctx, tx, "INSERT INTO role_discount_limits (role_id, max_discount_percent, updated_by, updated_at) VALUES (?, ?, ?, ?) "+
		"ON DUPLICATE KEY UPDATE max_discount_percent = VALUES(max_discount_percent), updated_by = VALUES(updated_by), updated_at = VALUES(updated_at)",
		limit.RoleID, *limit.Percent, scope.UserID, at)
	return err
}

func segmentRemoved(ctx context.Context, tx *database.Tx, _, id string) error {
	_, err := database.Exec(ctx, tx, "UPDATE price_lists SET segment_id = NULL WHERE segment_id = ?", id)
	return err
}

func purged(ctx context.Context, tx *database.Tx, entity *record.Entity, subject change.Ref) error {
	statements := map[string][]string{
		organizations.Record: {"DELETE FROM price_list_companies WHERE company_id = ?"},
		catalog.RecordType: {
			"DELETE FROM price_list_items WHERE product_id = ?", "DELETE FROM product_bundles WHERE product_id = ?",
			"DELETE FROM product_bundle_components WHERE component_product_id = ?",
		},
	}
	for _, statement := range statements[entity.Type] {
		if _, err := database.Exec(ctx, tx, statement, subject.ID); err != nil {
			return err
		}
	}
	return nil
}
