package enrichment

import (
	"context"
	"maps"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/fault"
	"aphel/module"
	"aphel/record"
)

const (
	overwrite             = "overwrite"
	codeAutomaticDisabled = "enrichment_automatic_disabled"
)

func onCompanies(entity *record.Entity) bool { return entity != nil && entity.Type == company }

func isAutomatic(ctx context.Context) (bool, error) {
	chosen, err := module.SettingsOf(ctx, moduleKey)
	return chosen.Flag(automatic), err
}

type outcome struct {
	Source *string  `json:"source"`
	Fields []string `json:"fields"`
}

var enrichCompany = &automation.Action{
	Key: "enrichment.enrich_company", Label: "Enriquecer empresa pelo CNPJ",
	Description: "Consulta o CNPJ da empresa na fonte pública configurada e preenche os campos mapeados. Só funciona com \"Permitir enriquecimento automático\" ligado nas configurações da extensão",
	Config: map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{overwrite: map[string]any{
			"type": "boolean", "description": "Substituir valores já preenchidos (padrão: só preenche campos vazios)",
		}},
	},
	Supports: onCompanies,
	Permissions: func(*record.Entity, map[string]any) []access.Permission {
		return []access.Permission{usage, crm.ReadCompanies, crm.UpdateCompanies}
	},
	RetrySafe: func(map[string]any) bool { return true },
	Check: func(ctx context.Context, validation *automation.Validation, config map[string]any) error {
		for _, key := range slices.Sorted(maps.Keys(config)) {
			if key != overwrite {
				validation.Problem(key, "unknown property")
			}
		}
		if _, valid := config[overwrite].(bool); config[overwrite] != nil && !valid {
			validation.Problem(overwrite, "must be a boolean")
		}
		allowed, err := isAutomatic(ctx)
		if err == nil && !allowed {
			validation.Problem("", "ligue \"Permitir enriquecimento automático\" nas configurações da extensão")
		}
		return err
	},
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		if allowed, err := isAutomatic(ctx); err != nil {
			return nil, err
		} else if !allowed {
			return nil, fault.New(fault.Validation, codeAutomaticDisabled, "o enriquecimento automático está desligado nas configurações da extensão")
		}
		lookup, err := lookUp(ctx, step.Record.ID, nil)
		if fault.Is(err, codeInvalidCNPJ) {
			return outcome{Fields: []string{}}, nil
		}
		if err != nil {
			return nil, err
		}
		replace, _ := config[overwrite].(bool)
		done, err := apply(ctx, lookup.ID, &applyRequest{Items: itemKeys(), OnlyBlank: !replace})
		if fault.Is(err, codeNothing) {
			return outcome{&lookup.Source, []string{}}, nil
		}
		if err != nil {
			return nil, err
		}
		return outcome{&done.Source, done.Fields}, nil
	},
}

var enriched = &automation.Trigger{
	Key: eventEnriched, Label: "Empresa enriquecida pelo CNPJ",
	Description: "Quando campos de uma empresa são preenchidos com dados públicos do CNPJ",
	Supports:    onCompanies,
	Listens:     func(event string) bool { return event == eventEnriched },
	Candidates: func(_ context.Context, event *change.Event) ([]automation.Candidate, error) {
		if event.Record == nil || event.Record.Type != company {
			return nil, nil
		}
		return []automation.Candidate{{Record: *event.Record, Moment: automation.MomentOf(eventEnriched, event)}}, nil
	},
}
