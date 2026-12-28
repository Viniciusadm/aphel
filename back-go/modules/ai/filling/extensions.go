package filling

import (
	"context"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/contracts/aifields"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/tenant"
)

var Permissions = []access.Definition{{Permission: review, Roles: []string{"admin", "manager"}}, {Permission: manage, Roles: []string{"admin"}}}

var PermissionLabels = []module.PermissionLabel{
	{Permission: string(review), Label: "Revisar os exemplos de correção da IA"},
	{Permission: string(manage), Label: "Configurar os campos preenchidos pela IA"},
}

var Tables = []string{"ai_field_rules", "ai_field_runs", "ai_field_decisions", "ai_field_examples"}

func Extensions() []any {
	return []any{
		ai.Task{Key: aifields.FillTask, Tier: ai.Fast, LabelPT: "Preencher campos com IA", LabelEN: "Fill fields with AI"},
		ai.Task{Key: aifields.ExamplesTask, Tier: ai.Embedding, LabelPT: "Exemplos de correção parecidos", LabelEN: "Similar correction examples"},
		exampleVectors, section{}, hooks, fillOperation,
	}
}

var fillOperation = module.Handle(aifields.Fill, module.Spec{
	Effect: module.Writes,
	Description: "Ask the AI to fill the empty fields of a record it is set up for, from the record's own text or from the text given, " +
		"and from files attached to the record (PDF or image, up to 5, read by models with the files capability): { record_type, record_id, text?, file_ids? } -> { queued: true }",
	Input: map[string]any{
		"type": "object", "required": []string{"record_type", "record_id"},
		"properties": map[string]any{
			"record_type": map[string]any{"type": "string"}, "record_id": map[string]any{"type": "string"}, "text": map[string]any{"type": "string"},
			"file_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": mostFiles},
		},
	},
	Output: map[string]any{"type": "object", "properties": map[string]any{"queued": map[string]any{"type": "boolean"}}},
}, queueFill)

func queueFill(ctx context.Context, request aifields.FillRequest) (answer aifields.Queued, err error) {
	wanted, err := commandOf(ctx, &request, byOperation)
	if err != nil {
		return answer, err
	}
	if written(wanted.Text) == nil {
		wanted.Text = nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return answer, err
	}
	err = db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		_, err := jobs.Enqueue(ctx, tx, wanted.job())
		return err
	})
	return aifields.Queued{Queued: true}, err
}

func Fill(ctx context.Context, reserved jobs.Reserved) error {
	var wanted command
	if err := reserved.Read(&wanted); err != nil {
		return err
	}
	switch wanted.Trigger {
	case onCreation, byHand:
	default:
		wanted.Trigger = byOperation
	}
	err := fill(actingAsAI(ctx), &wanted)
	if fault.Is(err, codeNotConfigured) || fault.Is(err, codeNoRecord) {
		return nil
	}
	return err
}
