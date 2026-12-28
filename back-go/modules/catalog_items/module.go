package catalog_items

import (
	"aphel/access"
	"aphel/change"
	catalog "aphel/contracts/catalog_items"
	lines "aphel/contracts/line_items"
	"aphel/contracts/merges"
	"aphel/httpapi"
	"aphel/module"
	"aphel/native"
	"aphel/record"
)

var resource = change.PublicResource{Key: kind, Schema: "ProductResponse"}

var Module = module.Module{
	Key:         catalog.Key,
	Name:        "Products",
	Description: "Catalog of products and services",
	Contracts:   []module.Contract{catalog.Contract},
	Entities:    []*record.Entity{entity},
	Tables:      []string{table},
	Routes: func(r *httpapi.Group) {
		native.Routes[request](r, native.Collection{Path: "/catalog-items", Param: "product_id", Kind: kind, Missing: catalog.ProductMissing, Plain: true})
	},
	Permissions: []access.Definition{
		{Permission: catalog.Read, RecordScoped: true, Reach: access.Organization, Roles: []string{"admin", "manager", "member"}},
		{Permission: catalog.Export, RecordScoped: true, Reach: access.Organization, Roles: []string{"admin", "manager"}},
		{Permission: catalog.Create, RecordScoped: true, Roles: []string{"admin"}},
		{Permission: catalog.Update, RecordScoped: true, Roles: []string{"admin"}},
		{Permission: catalog.Delete, RecordScoped: true, Roles: []string{"admin"}},
	},
	Public: []change.PublicEvent{
		{Type: "product.created", Resource: resource, Description: "A product was added to the catalog"},
		{Type: "product.updated", Resource: resource, Description: "Fields of a product changed", Previous: &change.Previous{Changes: true}},
		{Type: "product.deleted", Resource: resource, Description: "A product was removed from the catalog", Deleted: true},
	},
	Extensions: []any{merges.Owner(merging), catalog.References(references{}), lines.Catalog(lineCatalog{})},
	Migrations: []module.Migration{{Version: 1, Description: "create products", File: "0001_create_products.sql"}},
}

var merging = &native.Merging{
	Kind: kind, Kept: nameField, NotFound: catalog.ProductMissing,
	Keys: []string{nameField, codeField, priceField, currencyField, unitField, recurrenceField, termField, activeField, textField},
	Name: func(values record.Values) string {
		name, _ := values[nameField].(string)
		return name
	},
}
