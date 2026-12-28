package pricing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/change"
	"aphel/clock"
	catalog "aphel/contracts/catalog_items"
	lines "aphel/contracts/line_items"
	"aphel/contracts/pricing"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

const (
	eventBundled   = "product_bundle.updated"
	eventUnbundled = "product_bundle.removed"
	mostComponents = 50
)

type component struct {
	productID string
	quantity  decimal.Decimal
	position  int
}

type bundle struct {
	productID  string
	pricing    pricing.BundlePricing
	components []component
	updatedAt  time.Time
}

type componentRequest struct {
	ProductID string `json:"product_id"`
	Quantity  any    `json:"quantity"`
}

type bundleRequest struct {
	Pricing    pricing.BundlePricing `json:"pricing"`
	Components []componentRequest    `json:"components"`
}

type componentView struct {
	ProductID string  `json:"product_id"`
	Name      string  `json:"name"`
	Code      *string `json:"code"`
	Quantity  string  `json:"quantity"`
	UnitPrice string  `json:"unit_price"`
	Total     string  `json:"total"`
}

type bundleView struct {
	ProductID  string                `json:"product_id"`
	Pricing    pricing.BundlePricing `json:"pricing"`
	UnitPrice  string                `json:"unit_price"`
	Currency   string                `json:"currency"`
	Components []componentView       `json:"components"`
	UpdatedAt  string                `json:"updated_at"`
}

func bundleMissing() error {
	return fault.New(fault.NotFound, "product_bundle_not_found", "the product is not a bundle")
}

func (b *bundle) snapshot() map[string]any {
	if b == nil {
		return map[string]any{"bundle_pricing": nil, "bundle_components": nil}
	}
	written := make([]string, len(b.components))
	for index, known := range b.components {
		written[index] = known.productID + "x" + known.quantity.String()
	}
	return map[string]any{"bundle_pricing": b.pricing, "bundle_components": written}
}

func bundleChanges(before, after *bundle) ([]change.Field, error) {
	changes, err := change.Between(before.snapshot(), after.snapshot())
	if len(changes) == 2 && changes[0].Field == "bundle_components" {
		changes[0], changes[1] = changes[1], changes[0]
	}
	return changes, err
}

func (b *bundle) products(ctx context.Context) (map[string]lines.CatalogItem, error) {
	ids := []string{b.productID}
	for _, known := range b.components {
		ids = append(ids, known.productID)
	}
	return lines.CatalogItems(ctx, ids)
}

func (b *bundle) expand(ctx context.Context, listID *string) (*pricing.Expansion, error) {
	products, err := b.products(ctx)
	if err != nil {
		return nil, err
	}
	kit, found := products[b.productID]
	if !found {
		return nil, nil
	}
	prices, err := pricesOf(ctx, listID, products)
	if err != nil {
		return nil, err
	}
	expanded := &pricing.Expansion{ProductID: b.productID, Pricing: b.pricing, Currency: kit.Currency, Components: []pricing.Component{}}
	if prices.list != nil {
		expanded.Currency = prices.list.Currency
	}
	total := decimal.Zero
	for _, known := range b.components {
		product, found := products[known.productID]
		if !found {
			continue
		}
		price := prices.unit(&product, known.quantity)
		total = total.Add(price.Mul(known.quantity))
		expanded.Components = append(expanded.Components, pricing.Component{
			ProductID: product.ID, Name: product.Name, Code: product.Code, Quantity: known.quantity, UnitPrice: price,
		})
	}
	if expanded.UnitPrice = lines.Round(total); b.pricing == pricing.Fixed {
		expanded.UnitPrice = prices.unit(&kit, decimal.NewFromInt(1))
	}
	return expanded, nil
}

func (b *bundle) shown(ctx context.Context, listID *string) (*bundleView, error) {
	expanded, err := b.expand(ctx, listID)
	if err != nil || expanded == nil {
		return nil, err
	}
	view := &bundleView{
		ProductID: b.productID, Pricing: b.pricing, UnitPrice: lines.Money(expanded.UnitPrice), Currency: expanded.Currency,
		Components: make([]componentView, len(expanded.Components)), UpdatedAt: clock.Text(b.updatedAt),
	}
	for index, known := range expanded.Components {
		view.Components[index] = componentView{
			ProductID: known.ProductID, Name: known.Name, Code: known.Code, Quantity: known.Quantity.String(),
			UnitPrice: lines.Money(known.UnitPrice), Total: lines.Money(known.UnitPrice.Mul(known.Quantity)),
		}
	}
	return view, nil
}

func productOf(ctx context.Context, written string) (*lines.CatalogItem, error) {
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, catalog.ProductMissing()
	}
	products, err := lines.CatalogItems(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	product, found := products[id]
	if !found {
		return nil, catalog.ProductMissing()
	}
	return &product, nil
}

func showBundle(ctx context.Context, product string, list *string) (*bundleView, error) {
	if _, err := allowed(ctx, catalog.Read); err != nil {
		return nil, err
	}
	kit, err := productOf(ctx, product)
	if err != nil {
		return nil, err
	}
	listID := optional(list)
	if listID != nil {
		id, valid := clock.ParseID(*listID)
		if !valid {
			return nil, listMissing()
		}
		listID = &id
	}
	found, err := bundleOf(ctx, kit.ID)
	if err != nil || found == nil {
		return nil, err
	}
	return found.shown(ctx, listID)
}

func (r *bundleRequest) read(kit *lines.CatalogItem, problems *fault.Problems) *bundle {
	parsed := &bundle{productID: kit.ID, pricing: r.Pricing, components: []component{}}
	if len(r.Components) == 0 {
		problems.Check("components", "a bundle needs at least one component")
	}
	if len(r.Components) > mostComponents {
		problems.Check("components", fmt.Sprintf("a bundle can have at most %d components", mostComponents))
	}
	seen := map[string]bool{}
	for index, request := range r.Components {
		id, valid := clock.ParseID(strings.TrimSpace(request.ProductID))
		usable := false
		switch {
		case !valid:
			problems.Check(componentPath(index, "product_id"), productProblem)
		case id == kit.ID:
			problems.Check(componentPath(index, "product_id"), "a bundle cannot contain itself")
		case seen[id]:
			problems.Check(componentPath(index, "product_id"), repeated)
		default:
			usable = true
		}
		quantity, counted := quantityOf(lines.InputText(request.Quantity))
		if !counted {
			problems.Check(componentPath(index, "quantity"), quantityProblem)
		} else if usable {
			seen[id] = true
			parsed.components = append(parsed.components, component{id, quantity, index})
		}
	}
	return parsed
}

func componentPath(index int, key string) string { return fmt.Sprintf("components.%d.%s", index, key) }

func (b *bundle) check(ctx context.Context, kit *lines.CatalogItem, problems *fault.Problems) error {
	products, err := b.products(ctx)
	if err != nil {
		return err
	}
	bundled, err := bundledAmong(ctx, b.components)
	if err != nil {
		return err
	}
	for _, known := range b.components {
		product, found := products[known.productID]
		path := componentPath(known.position, "product_id")
		switch {
		case !found:
			problems.Check(path, unknownProduct)
		case bundled[known.productID]:
			problems.Check(path, "is a bundle; bundles cannot contain other bundles")
		case b.pricing == pricing.Sum && product.Currency != kit.Currency:
			problems.Check(path, "must be priced in "+kit.Currency+" to be summed into the bundle price")
		}
	}
	return nil
}

func nested(ctx context.Context, product string) error {
	owners, err := bundlesWith(ctx, product)
	if err != nil || len(owners) == 0 {
		return err
	}
	references, err := catalog.ReferencesOf(ctx)
	if err != nil {
		return err
	}
	existing, err := references.Existing(ctx, owners)
	if err != nil || len(existing) == 0 {
		return err
	}
	return fault.New(fault.Conflict, "product_bundle_nested", "the product is a component of another bundle and cannot become a bundle")
}

func writeBundle(ctx context.Context, product string, expected *time.Time, request *bundleRequest) (*bundleView, error) {
	scope, err := allowed(ctx, catalog.Update)
	if err != nil {
		return nil, err
	}
	kit, err := productOf(ctx, product)
	if err != nil {
		return nil, err
	}
	current, err := bundleOf(ctx, kit.ID)
	if err != nil {
		return nil, err
	}
	if current != nil {
		if err := crud.CheckVersion(expected, current.updatedAt); err != nil {
			return nil, err
		}
	}
	var problems fault.Problems
	next := request.read(kit, &problems)
	if err := next.check(ctx, kit, &problems); err != nil {
		return nil, err
	}
	if err := problems.Failure("invalid product bundle"); err != nil {
		return nil, err
	}
	if current == nil {
		if err := nested(ctx, kit.ID); err != nil {
			return nil, err
		}
	}
	changes, err := bundleChanges(current, next)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return current.shown(ctx, nil)
	}
	next.updatedAt = clock.Now()
	err = inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := storeBundle(ctx, tx, next, scope.UserID); err != nil {
			return err
		}
		return announceBundle(ctx, tx, kit.ID, eventBundled, changes, map[string]any{"name": kit.Name, "pricing": next.pricing, "components": len(next.components)})
	})
	if err != nil {
		return nil, err
	}
	return next.shown(ctx, nil)
}

func announceBundle(ctx context.Context, tx *database.Tx, product, event string, changes []change.Field, payload map[string]any) error {
	return change.Record(ctx, tx, change.Mutation{Record: &change.Ref{Type: catalog.RecordType, ID: product}, Type: event, Payload: payload, Changes: changes})
}

func dropBundle(ctx context.Context, product string) error {
	if _, err := allowed(ctx, catalog.Update); err != nil {
		return err
	}
	kit, err := productOf(ctx, product)
	if err != nil {
		return err
	}
	current, err := bundleOf(ctx, kit.ID)
	if err != nil {
		return err
	}
	if current == nil {
		return bundleMissing()
	}
	changes, err := bundleChanges(current, nil)
	if err != nil {
		return err
	}
	return inTransaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := deleteBundle(ctx, tx, kit.ID); err != nil {
			return err
		}
		return announceBundle(ctx, tx, kit.ID, eventUnbundled, changes, map[string]any{"pricing": current.pricing})
	})
}
