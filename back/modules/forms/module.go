package forms

import (
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/assignment"
	"aphel/contracts/automation"
	"aphel/contracts/deals"
	"aphel/contracts/leads"
	"aphel/contracts/people"
	"aphel/contracts/site"
	"aphel/httpapi"
	"aphel/module"
)

const (
	key       = "forms"
	canManage = access.Permission("forms.manage")

	eventCreated   = "lead_form.created"
	eventUpdated   = "lead_form.updated"
	eventDeleted   = "lead_form.deleted"
	eventSubmitted = "lead_form.submitted"
)

var Module = module.Module{
	Key:         key,
	Name:        "Lead forms",
	Description: "Public forms that create people and deals",
	Requires:    []string{people.Key},
	After:       []string{leads.Key, deals.Key, "tasks", assignment.Key},
	Permissions: []access.Definition{{Permission: canManage, Roles: []string{"admin"}}},
	Settings: []module.Setting{
		selection(settingTheme, "Tema padrão", "Visual dos formulários que não escolhem um tema próprio", "Limpo", "Suave", "Escuro", "Contorno"),
		selection(settingRadius, "Arredondamento padrão", "Cantos dos campos e do botão", "Reto", "Arredondado", "Pílula"),
		selection(settingFont, "Fonte padrão", "Família de letra usada nos formulários", "Do sistema", "Serifada", "Arredondada"),
		selection(settingWidth, "Largura padrão", "Largura máxima do formulário", "Estreita", "Média", "Larga"),
		{
			Key: settingLogo, Label: "Mostrar o logo da organização", Kind: module.Boolean, Default: true,
			Help: "O logo aparece no topo da página do formulário quando a organização tem um",
		},
	},
	Tables:     []string{formsTable, submissionsTable},
	Migrations: []module.Migration{{Version: 1, Description: "create lead forms and submissions", File: "0001_forms.sql"}},
	Public: []change.PublicEvent{{
		Type: eventSubmitted, Resource: people.Resource, Description: "A lead form was submitted, creating or updating the contact",
	}},
	Routes: func(r *httpapi.Group) {
		managementRoutes(r)
		publicRoutes(r)
	},
	Extensions: []any{
		&site.Embed{Kind: "form", Options: embedOptions, Render: embedded},
		automation.OnRecordEvent(eventSubmitted, "Formulário de captura enviado",
			"Quando um visitante envia um formulário de captura (o registro é o contato)", automation.Of(people.Record)),
	},
}

func selection(name, label, help string, labels ...string) module.Setting {
	known := choices[name]
	options := make([]module.Option, len(labels))
	for index, shown := range labels {
		options[index] = module.Option{Value: known.names[index], Label: shown}
	}
	return module.Setting{Key: name, Label: label, Help: help, Kind: module.Select, Default: known.usual, Options: options}
}

type choice struct {
	names []string
	usual string
}

func (c choice) valid(written string) string {
	if slices.Contains(c.names, written) {
		return written
	}
	return c.usual
}
