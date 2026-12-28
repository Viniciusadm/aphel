package proposals

import (
	"context"
	"maps"
	"slices"

	"aphel/access"
	"aphel/contracts/automation"
	"aphel/contracts/crm"
	"aphel/record"
)

const templateOption = "template_key"

var generateAction = &automation.Action{
	Key: "proposals.generate_proposal", Label: "Gerar proposta",
	Description: "Gera a proposta em PDF a partir de um modelo e anexa à oportunidade",
	Config: map[string]any{
		"type": "object",
		"properties": map[string]any{
			templateOption: map[string]any{"type": "string", "maxLength": 64, "description": "Chave do modelo; vazio usa o modelo padrão"},
		},
		"additionalProperties": false,
	},
	Supports: ofDeals,
	Permissions: func(*record.Entity, map[string]any) []access.Permission {
		return []access.Permission{generatePermission, crm.UpdateDeals}
	},
	Check: checkAction,
	Execute: func(ctx context.Context, step *automation.Step, config map[string]any) (any, error) {
		made, err := generate(ctx, step.Record.ID, choice{key: automation.Text(config, templateOption)}, "")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"document_id": made.ID, "number": made.Number, "file_id": made.FileID, "file_name": made.FileName, "template_name": made.TemplateName,
		}, nil
	},
}

func checkAction(ctx context.Context, validation *automation.Validation, config map[string]any) error {
	for _, name := range slices.Sorted(maps.Keys(config)) {
		if name != templateOption {
			validation.Problem(name, "unknown property")
		}
	}
	if _, text := config[templateOption].(string); !text && config[templateOption] != nil {
		validation.Problem(templateOption, "must be a string")
	}
	key, missing := automation.Text(config, templateOption), "there is no active template"
	var found *template
	var err error
	if key == "" {
		found, err = defaultTemplate(ctx)
	} else {
		missing = "template not found"
		found, err = templateBy(ctx, templateOption, key)
	}
	switch {
	case err != nil:
		return err
	case found == nil:
		validation.Problem(templateOption, missing)
	case !found.Active:
		validation.Problem(templateOption, "the template is inactive")
	}
	return nil
}
