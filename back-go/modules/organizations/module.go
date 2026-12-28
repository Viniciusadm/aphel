package organizations

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/merges"
	"aphel/contracts/organizations"
	contract "aphel/contracts/party"
	"aphel/contracts/webhooks"
	"aphel/database"
	"aphel/httpapi"
	"aphel/module"
	"aphel/native"
	"aphel/outbox"
	"aphel/party"
	"aphel/record"
	"aphel/tenant"
)

var Module = module.Module{
	Key:         organizations.Key,
	Name:        "Organizations",
	Description: "Companies, their hierarchy (company groups) and group totals",
	Contracts:   []module.Contract{organizations.Contract, contract.Contract},
	Entities:    []*record.Entity{entity},
	Tables:      []string{table},
	Routes:      routes,
	Permissions: []access.Definition{
		{Permission: organizations.Read, RecordScoped: true},
		{Permission: organizations.Create, RecordScoped: true},
		{Permission: organizations.Update, RecordScoped: true},
		{Permission: organizations.Delete, RecordScoped: true},
		{Permission: organizations.Export, RecordScoped: true},
		{Permission: organizations.Archive, RecordScoped: true, Roles: []string{"admin", "manager", "member"}},
	},
	Public:     party.PublicEvents("company", organizations.Resource, "company"),
	Consumers:  []outbox.Consumer{{Name: "organizations.hierarchy_restore", Accepts: func(event string) bool { return event == eventRestored }, Consume: restored}},
	Extensions: []any{party.Identified(kind), merges.Owner(merging), party.Engagement(kind, table), loader},
	Migrations: []module.Migration{
		{Version: 1, Description: "create organizations", File: "0001_create_organizations.sql"},
		{Version: 2, Description: "company detached parent", File: "0002_company_detached_parent.sql"},
		{Version: 3, Description: "add tax id", File: "0003_add_tax_id.sql"},
	},
}

var loader = &webhooks.Loader{Resource: kind, Load: func(ctx context.Context, id string) (any, error) {
	found, err := native.Visible(ctx, kind, id)
	if err == nil && found == nil {
		err = missing()
	}
	return found, err
}}

var merging = &native.Merging{
	Kind: kind, Kept: nameField, NotFound: missing,
	Keys: []string{
		nameField, domainField, websiteField, "industry", "size_range", "phone", "email", "owner_id",
		"address_street", "address_number", "address_complement", "address_district", "address_city", "address_state",
		"address_postal_code", "address_country", "description", "source",
	},
	Name: func(values record.Values) string {
		name, _ := values[nameField].(string)
		return name
	},
	Applying: joinGroups,
}

func joinGroups(ctx context.Context, tx *database.Tx, merge *native.Merge) error {
	primary, duplicate := merge.Primary.Record.ID, merge.Duplicate.Record.ID
	blocked := map[string]bool{primary: true, duplicate: true}
	for _, root := range []string{primary, duplicate} {
		members, err := subtree(ctx, tx, root)
		if err != nil {
			return err
		}
		for _, known := range members {
			blocked[known.id] = true
		}
	}
	merge.Merged[parentField] = nil
	for _, candidate := range []any{merge.Primary.Values[parentField], merge.Duplicate.Values[parentField]} {
		if parent, placed := candidate.(string); !placed || !blocked[parent] {
			merge.Merged[parentField] = candidate
			break
		}
	}
	_, err := reparent(ctx, tx, duplicate, &primary)
	return err
}

func restored(ctx context.Context, event change.Event) error {
	if event.Record == nil || event.Record.Type != kind {
		return nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error { return reattachChildren(ctx, tx, event.Record.ID) })
}

func routes(r *httpapi.Group) {
	native.Routes[request](r, native.Collection{Path: "/organizations", Param: "company_id", Kind: kind, Missing: missing})
	r.Get("/organizations/{company_id}/hierarchy", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(hierarchyOf(r.Context(), r.PathValue("company_id")))
	})
	r.Get("/organizations/{company_id}/group-totals", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(groupTotals(r.Context(), r.PathValue("company_id")))
	})
}
