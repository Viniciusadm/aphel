package line_items

import (
	"net/http"

	"aphel/access"
	lines "aphel/contracts/line_items"
	"aphel/httpapi"
	"aphel/module"
	"aphel/objects/settings"
	"aphel/record"
)

const table = "line_items"

var Module = module.Module{
	Key:         lines.Key,
	Name:        "Line items",
	Description: "Quantity, pricing, discounts and totals attached to records",
	Contracts:   []module.Contract{lines.Contract},
	Tables:      []string{table},
	Permissions: []access.Definition{{Permission: "line_items.read", Roles: []string{"admin", "manager", "member"}}},
	Settings: []module.Setting{{
		Key: amountMode, Label: "Valor da oportunidade", Kind: module.Select, Default: string(lines.Manual),
		Help: "Digitado: o valor é preenchido na oportunidade e os itens servem de referência. Soma dos itens: quando há itens, o valor é a soma deles e o campo fica só para leitura; sem itens, continua manual. Valores já gravados não mudam até os itens serem alterados.",
		Options: []module.Option{
			{Value: string(lines.Manual), Label: "Digitado manualmente"}, {Value: string(lines.FromItems), Label: "Soma dos itens"},
		},
	}},
	Routes: routes,
	Extensions: append([]any{
		lines.Changed, settings.TypedTable(table), section, lines.Lines(provider{}),
		&record.Hooks{Priority: 4, Validating: keepCurrency},
		&record.Hooks{Priority: module.UsualPriority, Purged: purge},
	}, operations...),
	Migrations: []module.Migration{
		{Version: 1, Description: "create line items", File: "0001_create_line_items.sql"},
		{Version: 2, Description: "move amount mode to module settings", File: "0002_amount_mode_to_module_settings.sql"},
	},
}

type orderRequest struct {
	ItemIDs []string `json:"item_ids"`
}

func routes(r *httpapi.Group) {
	const path = "/line-items/{record_type}/{record_id}/items"
	r.Get(path, func(w http.ResponseWriter, r *http.Request) error {
		subject, err := subjectOf(r.PathValue("record_type"), r.PathValue("record_id"))
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(shownSummary(summaryOf(r.Context(), subject)))
	})
	r.Post(path, func(w http.ResponseWriter, r *http.Request) error {
		subject, request, err := written[Request](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusCreated)(shownItem(add(r.Context(), subject, request)))
	})
	r.Patch(path+"/{item_id}", func(w http.ResponseWriter, r *http.Request) error {
		expected, err := httpapi.ExpectedVersion(r)
		if err != nil {
			return err
		}
		subject, request, err := written[Request](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(shownItem(update(r.Context(), subject, r.PathValue("item_id"), expected, request)))
	})
	r.Delete(path+"/{item_id}", func(w http.ResponseWriter, r *http.Request) error {
		subject, err := subjectOf(r.PathValue("record_type"), r.PathValue("record_id"))
		if err != nil {
			return err
		}
		return httpapi.Done(w, remove(r.Context(), subject, r.PathValue("item_id")))
	})
	r.Put(path+"/order", func(w http.ResponseWriter, r *http.Request) error {
		subject, request, err := written[orderRequest](w, r)
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(shownSummary(reorder(r.Context(), subject, request.ItemIDs)))
	})
	r.Post(path+"/apply-total", func(w http.ResponseWriter, r *http.Request) error {
		subject, err := subjectOf(r.PathValue("record_type"), r.PathValue("record_id"))
		if err != nil {
			return err
		}
		return httpapi.Respond(w, http.StatusOK)(shownSummary(applyTotal(r.Context(), subject)))
	})
}
