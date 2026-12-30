package catalog

import (
	"context"

	"aphel/fault"
	"aphel/module"
)

const (
	Key        = "catalog_items"
	RecordType = "catalog_items.item"

	Read   = "catalog_items.read"
	Create = "catalog_items.create"
	Update = "catalog_items.update"
	Delete = "catalog_items.delete"
	Export = "catalog_items.export"

	CodeProductNotFound = "product_not_found"
)

var Contract = module.Contract{Name: "catalog_items", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: RecordType, Kind: module.ReferenceKey, Description: "A catalog item record"},
	{Key: "catalog_items.references", Kind: module.ExtensionPointKey, Description: "Authorized catalog identities and portable code references"},
}}

func ProductMissing() error {
	return fault.New(fault.NotFound, CodeProductNotFound, "product was not found")
}

type CodedID struct {
	Code string
	ID   string
}

type References interface {
	Existing(ctx context.Context, ids []string) ([]string, error)
	Codes(ctx context.Context, ids []string) (map[string]*string, error)
	ByCodes(ctx context.Context, codes []string) ([]CodedID, error)
}

func ReferencesOf(ctx context.Context) (References, error) {
	return module.Require[References](ctx, "catalog_references_unavailable", "catalog references are not enabled")
}
