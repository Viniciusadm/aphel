package agents

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/ai"
	"aphel/contracts/approvals"
	"aphel/contracts/configuration"
	"aphel/database"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
	"aphel/record"
)

var everyone = []string{"admin", "manager", "member"}

var Permissions = []access.Definition{{Permission: use, Roles: everyone}, {Permission: manage, Roles: []string{"admin"}}}

var PermissionLabels = []module.PermissionLabel{
	{Permission: string(use), Label: "Usar o copiloto de IA nos registros"},
	{Permission: string(manage), Label: "Configurar os agentes de IA"},
}

var Tables = []string{"ai_agents", "ai_agent_runs", "ai_agent_run_steps", "ai_agent_waits"}

var Schedules = []jobs.Schedule{{Kind: WaitSweepJob, Cron: "0 20 * * * *", MaxAttempts: 1}}

var Consumers = []outbox.Consumer{
	{Name: "ai_agents.approvals", Accepts: answered, Consume: consumeApproval},
	{Name: "ai_agents.follow_ups", Accepts: func(kind string) bool { return kind == documentCreated }, Consume: consumeDocument},
	{Name: "ai_agents.resumes", Accepts: resumes, Consume: consumeResume},
}

func Extensions() []any {
	return []any{
		ai.Task{Key: AssistTask, Tier: ai.Strong, LabelPT: "Copiloto nos registros", LabelEN: "Record copilot"},
		ai.Task{Key: ConverseTask, Tier: ai.Strong, LabelPT: "Conversa com clientes", LabelEN: "Customer conversations"},
		ai.Task{Key: AutonomousTask, Tier: ai.Strong, LabelPT: "Agentes no modo autônomo", LabelEN: "Agents in autonomous mode"},
		&configuration.References{Kind: Reference, PackageKeys: packageKeys, Keys: agentKeys},
		approvals.MomentSource(moments), conversations{}, section{}, hooks,
	}
}

var hooks = &record.Hooks{
	Priority: module.UsualPriority,
	Saved:    afterSave,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return forget(ctx, tx, subject)
	},
}
