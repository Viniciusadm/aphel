package pricing

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	catalog "aphel/contracts/catalog_items"
	lines "aphel/contracts/line_items"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

const (
	catalogBatch = 1000

	moneyProblem    = "must be a non-negative number with at most 2 decimal places"
	quantityProblem = "must be a number greater than zero with at most 4 decimal places"
	productProblem  = "must be a product id"
	unknownProduct  = "is not a product of the organization"
	repeatedTier    = "the product already has a price for this minimum quantity"
)

type entry struct {
	id          string
	productID   string
	minQuantity decimal.Decimal
	unitPrice   decimal.Decimal
	position    int
}

type itemRequest struct {
	ProductID   string `json:"product_id"`
	UnitPrice   any    `json:"unit_price"`
	MinQuantity any    `json:"min_quantity,default"`
}

type itemsRequest struct {
	Items []itemRequest `json:"items"`
}

type Item struct {
	ID              string  `json:"id"`
	ProductID       string  `json:"product_id"`
	ProductName     string  `json:"product_name"`
	ProductCode     *string `json:"product_code"`
	ProductPrice    string  `json:"product_price"`
	ProductCurrency string  `json:"product_currency"`
	MinQuantity     string  `json:"min_quantity"`
	UnitPrice       string  `json:"unit_price"`
}

func signature(product string, quantity, price decimal.Decimal) string {
	return product + ":" + quantity.String() + "@" + price.String()
}

func signatures(entries []entry) []string {
	written := make([]string, len(entries))
	for index, known := range entries {
		written[index] = signature(known.productID, known.minQuantity, known.unitPrice)
	}
	slices.Sort(written)
	return slices.Compact(written)
}

func minimumOf(written string) (decimal.Decimal, bool) {
	if strings.TrimSpace(written) == "" {
		return decimal.NewFromInt(1), true
	}
	return quantityOf(written)
}

func quantityOf(written string) (decimal.Decimal, bool) {
	value, err := decimal.NewFromString(strings.TrimSpace(written))
	if err != nil {
		return value, false
	}
	return lines.NormalizeQuantity(value)
}

func tierFor(entries []entry, product string, quantity decimal.Decimal) *entry {
	var chosen, lowest *entry
	for index := range entries {
		known := &entries[index]
		if known.productID != product {
			continue
		}
		if lowest == nil || known.minQuantity.LessThan(lowest.minQuantity) {
			lowest = known
		}
		if !known.minQuantity.GreaterThan(quantity) && (chosen == nil || !known.minQuantity.LessThan(chosen.minQuantity)) {
			chosen = known
		}
	}
	return cmp.Or(chosen, lowest)
}

func itemsShown(ctx context.Context, entries []entry) ([]Item, error) {
	var ids []string
	for _, known := range entries {
		ids = append(ids, known.productID)
	}
	slices.Sort(ids)
	products := map[string]lines.CatalogItem{}
	for batch := range slices.Chunk(slices.Compact(ids), catalogBatch) {
		found, err := lines.CatalogItems(ctx, batch)
		if err != nil {
			return nil, err
		}
		for id, product := range found {
			products[id] = product
		}
	}
	listed := slices.DeleteFunc(slices.Clone(entries), func(known entry) bool {
		_, found := products[known.productID]
		return !found
	})
	slices.SortStableFunc(listed, func(left, right entry) int {
		return cmp.Or(cmp.Compare(left.position, right.position),
			strings.Compare(strings.ToLower(products[left.productID].Name), strings.ToLower(products[right.productID].Name)),
			left.minQuantity.Cmp(right.minQuantity))
	})
	shown := make([]Item, len(listed))
	for index, known := range listed {
		product := products[known.productID]
		shown[index] = Item{
			ID: known.id, ProductID: known.productID, ProductName: product.Name, ProductCode: product.Code,
			ProductPrice: lines.Money(product.Price), ProductCurrency: product.Currency,
			MinQuantity: known.minQuantity.String(), UnitPrice: lines.Money(known.unitPrice),
		}
	}
	return shown, nil
}

func listItems(ctx context.Context, id string) ([]Item, error) {
	list, err := listOf(ctx, id, catalog.Read)
	if err != nil {
		return nil, err
	}
	entries, err := entriesOf(ctx, list.ID, nil)
	if err != nil {
		return nil, err
	}
	return itemsShown(ctx, entries)
}

func parseItems(requests []itemRequest, problems *fault.Problems) []entry {
	if len(requests) > mostItems {
		problems.Check("items", fmt.Sprintf("a price list can have at most %d items", mostItems))
	}
	var parsed []entry
	seen := map[string]bool{}
	for index, request := range requests {
		at := func(key string) string { return fmt.Sprintf("items.%d.%s", index, key) }
		product, identified := clock.ParseID(strings.TrimSpace(request.ProductID))
		price, priced := lines.ParseMoney(lines.InputText(request.UnitPrice))
		quantity, counted := minimumOf(lines.InputText(request.MinQuantity))
		if !identified {
			problems.Check(at("product_id"), productProblem)
		}
		if !priced {
			problems.Check(at("unit_price"), moneyProblem)
		}
		if !counted {
			problems.Check(at("min_quantity"), quantityProblem)
		}
		if !identified || !priced || !counted {
			continue
		}
		if tier := product + quantity.String(); seen[tier] {
			problems.Check(at("min_quantity"), repeatedTier)
		} else {
			seen[tier] = true
		}
		parsed = append(parsed, entry{clock.NewID(), product, quantity, price, index})
	}
	return parsed
}

func checkProducts(ctx context.Context, parsed []entry, problems *fault.Problems) error {
	references, err := catalog.ReferencesOf(ctx)
	if err != nil {
		return err
	}
	ids := make([]string, len(parsed))
	for index, known := range parsed {
		ids[index] = known.productID
	}
	existing, err := references.Existing(ctx, ids)
	for _, known := range parsed {
		if !slices.Contains(existing, known.productID) {
			problems.Check(fmt.Sprintf("items.%d.product_id", known.position), unknownProduct)
		}
	}
	return err
}

func missingFrom(wanted, others []string) []string {
	missing := []string{}
	for _, known := range wanted {
		if _, found := slices.BinarySearch(others, known); !found {
			missing = append(missing, known)
		}
	}
	return missing
}

func replaceItems(ctx context.Context, id string, expected *time.Time, request *itemsRequest) ([]Item, error) {
	list, err := listOf(ctx, id, catalog.Update)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, list.UpdatedAt.Time); err != nil {
		return nil, err
	}
	var problems fault.Problems
	parsed := parseItems(request.Items, &problems)
	if err := checkProducts(ctx, parsed, &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure("invalid price list items"); err != nil {
		return nil, err
	}
	current, err := entriesOf(ctx, list.ID, nil)
	if err != nil {
		return nil, err
	}
	before, after := signatures(current), signatures(parsed)
	if slices.Equal(before, after) {
		return itemsShown(ctx, current)
	}
	removed, added := missingFrom(before, after), missingFrom(after, before)
	err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := storeEntries(ctx, tx, list.ID, parsed); err != nil {
			return err
		}
		if err := touchList(ctx, tx, list.ID, clock.Now()); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: listKind, ID: list.ID}, Type: eventReplaced,
			Payload: map[string]any{
				"key": list.Key, "name": list.Name, "currency": list.Currency, "items": len(parsed), "added": len(added), "removed": len(removed),
			},
			Changes: []change.Field{{Field: "items", Old: removed, New: added}},
		})
	})
	if err != nil {
		return nil, err
	}
	return itemsShown(ctx, parsed)
}
