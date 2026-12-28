package pricing

import (
	"context"
	"net/http"
	"strings"
	"time"

	"aphel/change"
	catalog "aphel/contracts/catalog_items"
	"aphel/contracts/organizations"
	contract "aphel/contracts/pricing"
	cleanup "aphel/contracts/reference_cleanup"
	"aphel/contracts/segments"
	"aphel/contracts/webhooks"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
)

var (
	listResource    = change.PublicResource{Key: listKind, Schema: "PriceListResponse"}
	productResource = change.PublicResource{Key: catalog.RecordType, Schema: "ProductResponse"}
)

var Module = module.Module{
	Key:         contract.Key,
	Name:        "Price lists",
	Description: "Price lists by currency, segment or company with validity periods and quantity tiers, product bundles and the maximum discount per role",
	Requires:    []string{catalog.Key},
	After:       []string{organizations.Key, segments.Key},
	Contracts:   []module.Contract{contract.Contract},
	Tables:      []string{"price_lists", "price_list_companies", "price_list_items", "product_bundle_components", "product_bundles", "role_discount_limits"},
	Routes:      routes,
	Public: []change.PublicEvent{
		{Type: eventCreated, Resource: listResource, Description: "A price list was created"},
		{Type: eventUpdated, Resource: listResource, Description: "Fields of a price list changed", Previous: &change.Previous{Changes: true}},
		{Type: eventDeleted, Resource: listResource, Description: "A price list was removed", Deleted: true},
		{Type: eventReplaced, Resource: listResource, Description: "The prices of a price list were replaced (items at `GET /pricing/{id}/items`)"},
		{Type: eventBundled, Resource: productResource, Description: "The bundle of a product was saved (components at `GET /pricing/items/{id}/bundle`)", Context: []string{"pricing", "components"}},
		{Type: eventUnbundled, Resource: productResource, Description: "A product stopped being a bundle"},
	},
	Extensions: []any{
		contract.Lists(resolver{}), contract.DiscountLimits(limitReader{}), contract.Bundles(expander{}), listSection, limitSection, listOperation, resolveOperation,
		&cleanup.Reference{Kinds: []string{segments.RecordType}, Removed: segmentRemoved},
		&record.Hooks{Priority: module.UsualPriority, Types: []string{organizations.Record, catalog.RecordType}, Purged: purged},
		&webhooks.Loader{Resource: listKind, Load: func(ctx context.Context, id string) (any, error) { return listOf(ctx, id, catalog.Read) }},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create price lists", File: "0001_create_price_lists.sql"}},
}

type listParameters struct {
	Currency *string `json:"currency" query:"currency"`
	Active   *bool   `json:"active" query:"active"`
	Search   *string `json:"search" query:"search"`
}

func (p *listParameters) page(ctx context.Context, offset, limit int) ([]List, int, error) {
	if _, err := allowed(ctx, catalog.Read); err != nil {
		return nil, 0, err
	}
	filter := &listFilter{currency: strings.ToUpper(httpapi.Trimmed(p.Currency)), active: p.Active, search: httpapi.Trimmed(p.Search)}
	return pageOfLists(ctx, filter, offset, limit)
}

type listInput struct {
	listParameters
	module.Window
}

type listPage struct {
	Data  []List `json:"data"`
	Total int    `json:"total"`
}

var listOperation = module.Handle(module.Operation[listInput, listPage]{Key: "pricing.list"}, module.Spec{
	Description: "Price lists, the default of each currency first: { currency?, active?, search?, page?, per_page? } -> { data, total }", Effect: module.Reads,
}, func(ctx context.Context, input listInput) (listPage, error) {
	offset, limit := input.Bounds()
	found, total, err := input.page(ctx, offset, limit)
	return listPage{append([]List{}, found...), total}, err
})

var resolveOperation = module.Handle(module.Operation[resolveInput, map[string]any]{Key: "pricing.resolve"}, module.Spec{
	Description: "Unit price of a product from a price list (quantity tiers applied): { product_id, price_list_id? , currency? (required without price_list_id; picks the list for the company or the currency default), company_id?, quantity? (default 1), on? (YYYY-MM-DD, default today) } -> { price_list: { id, name, currency } | null, unit_price (string) | null, currency, quantity, on }",
	Effect:      module.Reads,
}, resolvePrice)

func versioned[I, O any](param string, work func(context.Context, string, *time.Time, *I) (O, error)) httpapi.Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		request, err := httpapi.Body[I](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(work(r.Context(), r.PathValue(param), expected, &request))
	}
}

func routes(r *httpapi.Group) {
	const list, items, bundle = "/pricing/{price_list_id}", "/pricing/{price_list_id}/items", "/pricing/items/{product_id}/bundle"
	r.Get("/pricing", answerLists)
	r.Post("/pricing", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[listRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(createList(r.Context(), &request))
	})
	r.Get(list, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listOf(r.Context(), r.PathValue("price_list_id"), catalog.Read))
	})
	r.Patch(list, versioned("price_list_id", updateList))
	r.Delete(list, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, removeList(r.Context(), r.PathValue("price_list_id")))
	})
	r.Get(items, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(listItems(r.Context(), r.PathValue("price_list_id")))
	})
	r.Put(items, versioned("price_list_id", replaceItems))
	r.Get("/pricing/discount-limits", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(limits(r.Context()))
	})
	r.Put("/pricing/discount-limits", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[limitsRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(setLimits(r.Context(), &request))
	})
	r.Get(bundle, answerBundle)
	r.Put(bundle, versioned("product_id", writeBundle))
	r.Delete(bundle, func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Done(w, dropBundle(r.Context(), r.PathValue("product_id")))
	})
}

func answerLists(w http.ResponseWriter, r *http.Request) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	wanted, err := httpapi.Query[listParameters](r)
	if err != nil {
		return err
	}
	found, total, err := wanted.page(r.Context(), page.Offset(), page.Size)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func answerBundle(w http.ResponseWriter, r *http.Request) error {
	wanted, err := httpapi.Query[struct {
		List *string `query:"price_list_id"`
	}](r)
	if err != nil {
		return err
	}
	return httpapi.Respond(w, http.StatusOK)(showBundle(r.Context(), r.PathValue("product_id"), wanted.List))
}
