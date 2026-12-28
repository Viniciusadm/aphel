package catalog_items

import (
	"context"
	"slices"

	"aphel/access"
	catalog "aphel/contracts/catalog_items"
	lines "aphel/contracts/line_items"
	"aphel/database"
	"aphel/fields"
	"aphel/native"
	"aphel/tenant"
)

const mostAtOnce = 1000

func codeTaken(ctx context.Context, tx *database.Tx, code, except string) (bool, error) {
	found, err := database.First(ctx, tx, database.Value[string], "SELECT id FROM products WHERE active_code = ? AND id <> ? LIMIT 1", code, except)
	return found != nil, err
}

func selected[T any](ctx context.Context, scan func(database.Row) (T, error), statement string, wanted []string) ([]T, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	var found []T
	for batch := range slices.Chunk(slices.Compact(slices.Sorted(slices.Values(wanted))), mostAtOnce) {
		rows, err := database.Select(ctx, db, scan, database.NewStatement(statement).AddList(batch))
		if err != nil {
			return nil, err
		}
		found = append(found, rows...)
	}
	return found, nil
}

func readsCatalog(ctx context.Context) (bool, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return false, err
	}
	return scope.RequireOrganization(catalog.Read) == nil || scope.Has(access.SettingsManage), nil
}

type references struct{}

func (references) Existing(ctx context.Context, ids []string) ([]string, error) {
	if allowed, err := readsCatalog(ctx); err != nil || !allowed {
		return nil, err
	}
	return selected(ctx, database.Value[string], "SELECT id FROM products WHERE deleted_at IS NULL AND id IN ", ids)
}

type codedProduct struct {
	id   string
	code *string
}

func scanCoded(row database.Row) (found codedProduct, err error) {
	return found, row.Scan(&found.id, &found.code)
}

func (references) Codes(ctx context.Context, ids []string) (map[string]*string, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	found, err := selected(ctx, scanCoded, "SELECT id, code FROM products WHERE deleted_at IS NULL AND id IN ", ids)
	codes := make(map[string]*string, len(found))
	for _, known := range found {
		codes[known.id] = known.code
	}
	return codes, err
}

func (references) ByCodes(ctx context.Context, codes []string) ([]catalog.CodedID, error) {
	if err := access.Require(ctx, access.SettingsManage); err != nil {
		return nil, err
	}
	return selected(ctx, func(row database.Row) (found catalog.CodedID, err error) {
		return found, row.Scan(&found.Code, &found.ID)
	}, "SELECT active_code, id FROM products WHERE deleted_at IS NULL AND active_code IN ", codes)
}

type lineCatalog struct{}

func (lineCatalog) RecordType() string { return kind }

func (lineCatalog) Items(ctx context.Context, ids []string) ([]lines.CatalogItem, error) {
	if allowed, err := readsCatalog(ctx); err != nil || !allowed {
		return nil, err
	}
	owner, err := native.EntityOf(ctx, kind)
	if err != nil {
		return nil, err
	}
	set, err := fields.Visible(ctx, owner)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc([]string{nameField, unitField, currencyField, priceField, recurrenceField, termField}, set.Hides) {
		return nil, nil
	}
	coded := !set.Hides(codeField)
	return selected(ctx, func(row database.Row) (found lines.CatalogItem, err error) {
		err = row.Scan(&found.ID, &found.Code, &found.Name, &found.Unit, &found.Currency, &found.Price, &found.Recurrence, &found.TermMonths, &found.Active)
		if !coded {
			found.Code = nil
		}
		return found, err
	}, "SELECT id, code, name, unit, currency, price, recurrence, term_months, is_active FROM products WHERE deleted_at IS NULL AND id IN ", ids)
}
