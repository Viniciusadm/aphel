package assistant

import (
	"time"

	"aphel/access"
	"aphel/contracts/ai"
	"aphel/jobs"
	"aphel/limit"
	"aphel/module"
)

const (
	key        = "assistant"
	actorKind  = "assistant"
	chatTask   = "assistant.chat"
	updateJob  = "assistant.update"
	guidance   = "instructions"
	webhook    = "/public/assistant/telegram"
	botKind    = "assistant.telegram"
	botRecord  = "00000000-0000-0000-0000-000000000000"
	tokenKey   = "telegram_token"
	webhookKey = "telegram_webhook_secret"

	use    access.Permission = "assistant.use"
	manage access.Permission = "assistant.manage"
)

var webhookCalls = limit.Limiter{Scope: "assistant.webhook", Limit: 600, Window: time.Minute}

var Module = module.Module{
	Key: key, Name: "Assistente", Requires: []string{ai.Key},
	Description: "An AI assistant for the organization's members on an internal Telegram bot: they link their Telegram account and look up or change Aphel data in plain language, with their own permissions and a confirmation before every change. It is separate from the customer channels of the inbox",
	Settings: []module.Setting{{
		Key: guidance, Label: "Instruções para o assistente", Kind: module.LongText,
		Help: "O que o assistente deve saber sobre a organização e o jeito de trabalhar: o que significam os campos, como a equipe chama as coisas. Vai junto de toda conversa",
	}},
	Permissions: []access.Definition{{Permission: use, Roles: []string{"admin"}}, {Permission: manage, Roles: []string{"admin"}}},
	PermissionLabels: []module.PermissionLabel{
		{Permission: string(use), Label: "Usar o assistente pelo Telegram"}, {Permission: string(manage), Label: "Configurar o assistente"},
	},
	Tables:     []string{"assistant_telegram", "assistant_links", "assistant_link_codes", "assistant_messages", "assistant_pending"},
	Routes:     routes,
	Jobs:       map[string]jobs.Handler{updateJob: answerUpdate},
	Extensions: []any{ai.Task{Key: chatTask, Tier: ai.Strong, LabelPT: "Assistente da equipe", LabelEN: "Team assistant"}},
	Migrations: []module.Migration{{
		Version: 1, Description: "create the assistant bot, links, codes, messages and pending changes", File: "0001_create_assistant.sql",
	}},
}
