package enrichment

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/organizations"
	"aphel/httpapi"
	"aphel/module"
)

const (
	moduleKey     = "enrichment"
	usage         = access.Permission("enrichment.use")
	eventEnriched = "company.enriched"
)

var Module = module.Module{
	Key:              moduleKey,
	Name:             "Data enrichment",
	Version:          "0.1.0",
	Description:      "Looks up public data by identifier (company data by CNPJ, address by postal code) in the sources contributed by plugins to `enrichment.source`, and fills the chosen fields, recording the source of each value. Always triggered manually unless the automation is enabled",
	After:            []string{"deals", "tasks"},
	Permissions:      []access.Definition{{Permission: usage}},
	PermissionLabels: []module.PermissionLabel{{Permission: string(usage), Label: "Consultar CNPJ e aplicar dados públicos às empresas"}},
	Events:           []module.Event{{Type: eventEnriched, Description: "Campos de uma empresa foram preenchidos com dados públicos do CNPJ"}},
	Settings:         settings(),
	Routes:           routes,
	Public:           []change.PublicEvent{{Type: eventEnriched, Resource: organizations.Resource, Description: "Fields of the company were filled from a public CNPJ lookup"}},
	Extensions:       append([]any{enrichCompany, enriched}, operations...),
	Migrations:       []module.Migration{{Version: 1, Description: "create enrichment lookups and field sources", File: "0001_enrichment.sql"}},
	Lifecycle:        module.Lifecycle{Export: counted, Purge: purge},
}

func requested(ctx context.Context, request lookupRequest) (*lookupView, error) {
	id, valid := clock.ParseID(request.CompanyID)
	if !valid {
		return nil, coded(codeInvalidRequest, "invalid identifier", "company_id", "must be a valid id")
	}
	return lookUp(ctx, id, request.CNPJ)
}

func routes(r *httpapi.Group) {
	r.Get("/enrichment/organizations/{company_id}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(overviewOf(r.Context(), r.PathValue("company_id")))
	})
	r.Post("/enrichment/lookups", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[lookupRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(requested(r.Context(), request))
	})
	r.Post("/enrichment/lookups/{lookup_id}/apply", func(w http.ResponseWriter, r *http.Request) error {
		request, err := httpapi.Body[applyRequest](w, r)
		if err != nil {
			return err
		}
		if _, valid := clock.ParseID(r.PathValue("lookup_id")); !valid {
			return lookupMissing()
		}
		if err := request.check(); err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(apply(r.Context(), r.PathValue("lookup_id"), &request))
	})
	r.Get("/enrichment/postal-codes/{postal_code}", func(w http.ResponseWriter, r *http.Request) error {
		return httpapi.Respond(w, http.StatusOK)(addressAt(r.Context(), r.PathValue("postal_code")))
	})
}

type applyInput struct {
	LookupID string `json:"lookup_id"`
	applyRequest
}

type cnpjInput struct {
	CNPJ string `json:"cnpj"`
}

type postalInput struct {
	PostalCode string `json:"postal_code"`
}

var operations = []any{
	module.Handle(module.Operation[lookupRequest, *lookupView]{Key: "enrichment.lookup"}, module.Spec{Effect: module.External, Description: "Look up a company's CNPJ in the sources contributed by plugins and cache the field-by-field proposal without changing the company: { company_id, cnpj? } -> { id, company_id, cnpj, source, fetched_at, items: [{ data_key, label, field_key, current, proposed, changed }] }"}, requested),
	module.Handle(module.Operation[postalInput, *postalAddress]{Key: "enrichment.postal_code"}, module.Spec{Effect: module.External, Description: "Look up the address of a Brazilian postal code (CEP) in the sources contributed by plugins; nothing is stored: { postal_code } -> { postal_code, source, address: { address_street?, address_complement?, address_district?, address_city?, address_city_code?, address_state?, address_postal_code } }"},
		func(ctx context.Context, input postalInput) (*postalAddress, error) {
			return addressAt(ctx, input.PostalCode)
		}),
	module.Handle(module.Operation[cnpjInput, *companyData]{Key: "enrichment.cnpj"}, module.Spec{Effect: module.External, Description: "Look up a CNPJ in the sources contributed by plugins and return every item the source gave, nothing stored or applied: { cnpj } -> { cnpj (14 digits), source, data: { legal_name?, trade_name?, activity?, cnae_main? (7 digits), cnae_secondary? (7-digit codes separated by commas), address_*?, ... } }. Needs enrichment.use"},
		func(ctx context.Context, input cnpjInput) (*companyData, error) { return dataOf(ctx, input.CNPJ) }),
	module.Handle(module.Operation[applyInput, *applied]{Key: "enrichment.apply"}, module.Spec{Effect: module.Writes, Durable: true, Description: "Apply chosen items of a lookup (within 60 minutes) to the company: { lookup_id, items: [data_key], only_blank? } -> { company_id, source, cnpj, fields }"},
		func(ctx context.Context, input applyInput) (*applied, error) {
			if err := input.check(); err != nil {
				return nil, err
			}
			return apply(ctx, input.LookupID, &input.applyRequest)
		}),
}
