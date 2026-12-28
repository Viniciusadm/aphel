package bots

import (
	"aphel/access"
	"aphel/contracts/ai"
	"aphel/contracts/messaging"
	"aphel/contracts/tickets"
	"aphel/jobs"
	"aphel/module"
	"aphel/outbox"
)

const (
	key       = "bots"
	actorKind = "bot"

	canRead   access.Permission = "bots.read"
	canManage access.Permission = "bots.manage"
)

var Module = module.Module{
	Key:         key,
	Name:        "Bots",
	Description: "Chat bots on the messaging channels: a menu chosen by the contact's profile, answers, a conversation with an AI agent and passing to a person with the ticket already open",
	Requires:    []string{"messaging"},
	After:       []string{ai.Key, tickets.Key},
	Permissions: []access.Definition{
		{Permission: canRead, Roles: []string{"admin", "manager", "member"}},
		{Permission: canManage, Roles: []string{"admin"}},
	},
	PermissionLabels: []module.PermissionLabel{
		{Permission: string(canRead), Label: "Ver o que o bot fez nas conversas"},
		{Permission: string(canManage), Label: "Configurar os bots"},
	},
	Routes:    routes,
	Tables:    []string{"bot_flows", "bot_sessions", "bot_session_steps"},
	Jobs:      map[string]jobs.Handler{expireJob: expire},
	Schedules: []jobs.Schedule{{Kind: expireJob, Cron: "0 * * * * *", MaxAttempts: 1}},
	Consumers: []outbox.Consumer{{Name: "bots.conversations", Accepts: follows, Consume: consume}},
	Extensions: []any{
		&messaging.Router{Key: key, Claims: claims}, section,
	},
	Migrations: []module.Migration{{Version: 1, Description: "create bot flows and sessions", File: "0001_create_bots.sql"}},
}
