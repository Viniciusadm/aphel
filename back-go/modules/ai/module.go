package ai

import (
	"context"
	"slices"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/module"
	"aphel/modules/ai/agents"
	"aphel/modules/ai/filling"
	"aphel/modules/ai/gateway"
	"aphel/modules/ai/teaching"
)

const pruneJob = "ai.prune_payloads"

var (
	models  = &gateway.Gateway{Inform: teaching.Inform}
	vectors = &gateway.Vectors{Gateway: models}
)

func most(limit int64) *int64 { return &limit }

var Module = module.Module{
	Key:         ai.Key,
	Name:        "AI",
	Version:     "0.3.0",
	Description: "AI for the whole platform: providers and models with prices, routing by task with fallback, limits, a cost log, transcription, embeddings, the record summary, next actions, writing and query assistants, fields filled by AI with a review queue, and AI agents that help on records or work on them alone",
	Contracts:   []module.Contract{ai.Contract},
	Permissions: slices.Concat([]access.Definition{{Permission: gateway.Use}, {Permission: gateway.ViewUsage}},
		filling.Permissions, agents.Permissions, teaching.Permissions),
	PermissionLabels: slices.Concat([]module.PermissionLabel{
		{Permission: string(gateway.Use), Label: "Usar o assistente de IA"},
		{Permission: string(gateway.ViewUsage), Label: "Ver o uso e o registro de chamadas da IA"},
	}, filling.PermissionLabels, agents.PermissionLabels, teaching.PermissionLabels),
	Tables: slices.Concat(filling.Tables, teaching.Tables, agents.Tables),
	Settings: []module.Setting{
		{Key: gateway.SettingDaily, Label: "Limite diário de chamadas", Help: "Chamadas aos provedores por dia, somando todas as tarefas", Kind: module.Number, Required: true, Default: gateway.UsualDaily, Min: most(1), Max: most(1_000_000)},
		{Key: gateway.SettingHourly, Label: "Limite por usuário por hora", Help: "Chamadas feitas pelo sistema (automações, atendimento automático) não entram neste limite", Kind: module.Number, Required: true, Default: gateway.UsualHourly, Min: most(1), Max: most(10_000)},
		{Key: gateway.SettingPersonal, Label: "Enviar dados pessoais", Help: "Desligado, campos marcados como dados pessoais (nome, e-mail, telefone…) e nomes de pessoas não são enviados. Campos sensíveis nunca são enviados", Kind: module.Boolean, Default: true},
		{Key: gateway.SettingKept, Label: "Guardar pedidos e respostas (dias)", Help: "0 não guarda o conteúdo enviado à IA. Acima de 0, o pedido e a resposta de cada chamada ficam disponíveis para revisão por esse número de dias", Kind: module.Number, Default: 0, Min: most(0), Max: most(gateway.LongestKept)},
	},
	Migrations: []module.Migration{
		{Version: 1, Description: "create ai call log and daily usage", File: "0001_ai.sql"},
		{Version: 2, Description: "providers, models and routing", File: "0002_providers_and_routes.sql"},
		{Version: 3, Description: "embeddings searched by meaning", File: "0003_embeddings.sql"},
		{Version: 4, Description: "create AI field rules, decisions and examples", File: "0004_create_ai_fields.sql"},
		{Version: 5, Description: "create AI agents and their runs", File: "0005_create_ai_agents.sql"},
		{Version: 6, Description: "add the autonomous mode to AI agents", File: "0006_add_autonomous_mode.sql"},
		{Version: 7, Description: "choose which agent actions need approval", File: "0007_approval_scope.sql"},
		{Version: 8, Description: "let autonomous agents wait for a document", File: "0008_agent_waits.sql"},
		{Version: 9, Description: "create the rules taught to the AI, their history and where knowledge was used", File: "0009_ai_knowledge.sql"},
	},
	Lifecycle: module.Lifecycle{Validate: gateway.Validate, Export: export, Purge: gateway.Purge},
	Routes: func(r *httpapi.Group) {
		routes(r)
		filling.Routes(r)
		agents.Routes(r)
		teaching.Routes(r)
	},
	Consumers: agents.Consumers,
	Jobs: map[string]jobs.Handler{
		gateway.ReindexJob:  vectors.Reindex,
		pruneJob:            func(ctx context.Context, _ jobs.Reserved) error { return gateway.PrunePayloads(ctx) },
		filling.FillJob:     filling.Fill,
		agents.StartJob:     agents.Start,
		agents.FollowUpJob:  agents.FollowUp,
		agents.WaitSweepJob: agents.SweepWaits,
	},
	Schedules:  append([]jobs.Schedule{{Kind: pruneJob, Cron: "0 15 3 * * *", MaxAttempts: 1}}, agents.Schedules...),
	Extensions: slices.Concat(extensions(), operations(), filling.Extensions(), agents.Extensions(), teaching.Extensions()),
}

func extensions() []any {
	return []any{
		ai.Task{Key: ai.TranscribeTask, Tier: ai.Transcription, LabelPT: "Transcrição de áudio", LabelEN: "Audio transcription"},
		ai.Task{Key: summaryTask, Tier: ai.Strong, LabelPT: "Resumo do registro", LabelEN: "Record summary"},
		ai.Task{Key: actionsTask, Tier: ai.Strong, LabelPT: "Sugestões de próximas ações", LabelEN: "Next action suggestions"},
		ai.Task{Key: composeTask, Tier: ai.Strong, LabelPT: "Assistente de redação", LabelEN: "Writing assistant"},
		ai.Task{Key: queryTask, Tier: ai.Fast, LabelPT: "Consulta em linguagem natural", LabelEN: "Natural language query"},
		ai.Task{Key: ai.PluginTask, Tier: ai.Strong, LabelPT: "Uso por plugins", LabelEN: "Use by plugins"},
		models, vectors, contexts{}, gateway.Section{},
	}
}

func export(ctx context.Context) (any, error) {
	month, err := gateway.MonthTotals(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"note":         "ai_calls holds call metadata and cost; prompts and answers are kept in ai_call_payloads only when keep_prompts_days is above 0",
		"last_30_days": map[string]any{"calls": month.Calls, "errors": month.Errors, "input_tokens": month.InputTokens, "output_tokens": month.OutputTokens},
	}, nil
}
