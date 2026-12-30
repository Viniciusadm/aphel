package proposals

import (
	"context"
	"net/http"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/files"
	"aphel/httpapi"
	"aphel/module"
	"aphel/record"
)

const (
	manage             access.Permission = "proposals.manage"
	generatePermission access.Permission = "proposals.generate"
)

var Module = module.Module{
	Key:         "proposals",
	Name:        "Proposals",
	Description: "Document templates and PDF proposals generated from deals",
	Version:     "0.1.0",
	Requires:    []string{"documents", "deals"},
	After:       []string{"quotes"},
	Permissions: []access.Definition{{Permission: manage}, {Permission: generatePermission}},
	PermissionLabels: []module.PermissionLabel{
		{Permission: string(manage), Label: "Gerenciar modelos de proposta"},
		{Permission: string(generatePermission), Label: "Gerar e ver propostas"},
	},
	Events: []module.Event{
		{Type: generated, Description: "Uma proposta em PDF foi gerada e anexada à oportunidade"},
		{Type: templateCreated, Description: "Um modelo de proposta foi criado"},
		{Type: templateUpdated, Description: "Um modelo de proposta foi alterado"},
		{Type: templateDeleted, Description: "Um modelo de proposta foi excluído"},
	},
	Public: []change.PublicEvent{{
		Type: generated, Resource: change.PublicResource{Key: crm.Deal, Schema: "DealDetailResponse"}, Description: "A proposal PDF was generated and attached to the deal",
	}},
	Routes:    routes,
	Lifecycle: module.Lifecycle{Enabled: seedTemplate},
	Extensions: []any{
		files.Reference{Table: "proposals_documents", Column: "file_id"}, section, generateAction,
		automation.OnRecordEvent(generated, "Proposta gerada", "Quando uma proposta em PDF é gerada e anexada à oportunidade", ofDeals),
		module.Handle(module.Operation[operationInput, *document]{Key: "proposals.generate"}, module.Spec{
			Description: "Generate a PDF proposal for a deal and attach it (needs proposals.generate and edit access to the deal; the default active template when none is given): { deal_id, template_id?, template_key?, quote_id? }",
			Effect:      module.Writes, Durable: true,
		}, operate),
	},
	Migrations: []module.Migration{{Version: 1, Description: "create proposal templates, counters and documents", File: "0001_templates_documents.sql"}},
}

func ofDeals(entity *record.Entity) bool { return entity.Type == crm.Deal }

func routes(r *httpapi.Group) {
	const all, one, id = "/proposals/templates", "/proposals/templates/{template_id}", "template_id"
	r.Get("/proposals/variables", httpapi.Listing(listVariables))
	r.Get(all, httpapi.Listing(visibleTemplates))
	r.Post(all, httpapi.Taking(http.StatusCreated, createTemplate))
	r.Post(all+"/validate", httpapi.Taking(http.StatusOK, validate))
	r.Get(one, httpapi.Finding(id, func(ctx context.Context, written string) (*template, error) {
		return visibleTemplate(ctx, written, false)
	}))
	r.Patch(one, httpapi.Changing(http.StatusOK, id, updateTemplate))
	r.Delete(one, httpapi.Removing(id, deleteTemplate))
	r.Post("/proposals/preview", httpapi.Taking(http.StatusOK, previewTemplate))
	r.Get("/proposals/deals/{deal_id}/documents", httpapi.Finding("deal_id", listDocuments))
	r.Post("/proposals/deals/{deal_id}/documents", httpapi.Changing(http.StatusCreated, "deal_id", generateFor))
}

func reader(ctx context.Context) (manages bool, err error) {
	if access.Require(ctx, generatePermission) == nil {
		return access.Require(ctx, manage) == nil, nil
	}
	return true, access.Require(ctx, manage)
}

func listVariables(ctx context.Context) ([]variable, error) {
	if _, err := reader(ctx); err != nil {
		return nil, err
	}
	known, err := variables(ctx)
	if err != nil {
		return nil, err
	}
	return known.entries, nil
}

func visibleTemplates(ctx context.Context) ([]template, error) {
	manages, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	return listTemplates(ctx, manages)
}

func visibleTemplate(ctx context.Context, written string, hidden bool) (*template, error) {
	manages, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	found, err := requireTemplate(ctx, written)
	if err == nil && !found.Active && !manages && !hidden {
		return nil, templateMissing()
	}
	return found, err
}

type validation struct {
	Valid  bool    `json:"valid"`
	Issues []issue `json:"issues"`
}

func validate(ctx context.Context, written struct {
	Body string `json:"body"`
}) (*validation, error) {
	if err := access.Require(ctx, manage); err != nil {
		return nil, err
	}
	known, err := variables(ctx)
	if err != nil {
		return nil, err
	}
	found := parse(written.Body).check(known)
	return &validation{len(found) == 0, found}, nil
}

func listDocuments(ctx context.Context, written string) ([]document, error) {
	for _, permission := range []access.Permission{generatePermission, crm.ReadDeals} {
		if err := access.Require(ctx, permission); err != nil {
			return nil, err
		}
	}
	deal, valid := clock.ParseID(written)
	if !valid {
		return nil, dealMissing()
	}
	if _, err := loadDeal(ctx, deal); err != nil {
		return nil, err
	}
	return documentsOf(ctx, deal)
}
