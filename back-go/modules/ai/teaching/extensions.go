package teaching

import (
	"context"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/mail"
	"aphel/module"
	"aphel/payload"
	"aphel/record"
)

const (
	ruleNotice = "ai_rule_changed"
	ruleLink   = "/ai-knowledge"
)

var Permissions = []access.Definition{{Permission: teach, Roles: []string{"admin", "manager", "member"}}}

var PermissionLabels = []module.PermissionLabel{{Permission: string(teach), Label: "Ver e ensinar o que a IA sabe"}}

var Tables = []string{"ai_knowledge_rules", "ai_knowledge_changes", "ai_knowledge_uses"}

func Extensions() []any {
	return append([]any{
		ai.Task{Key: TeachTask, Tier: ai.Strong, LabelPT: "Organizar o que a equipe ensina à IA", LabelEN: "Organize what the team teaches the AI"},
		usageLog{}, section{}, hooks, notifications.Definition{Kind: ruleNotice, Channels: notifications.Channels},
		&notifications.Source{Key: "ai_knowledge", Accepts: func(event string) bool { return event == ruleChanged }, Intents: intents},
		&notifications.Texts{Headline: headline},
	}, sources...)
}

var hooks = &record.Hooks{
	Priority: module.UsualPriority,
	Purged: func(ctx context.Context, tx *database.Tx, _ *record.Entity, subject change.Ref) error {
		return forget(ctx, tx, subject)
	},
}

func intents(_ context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	var told map[string]any
	if err := payload.DecodeValues(event.Payload, &told, "rule event"); err != nil {
		return nil, err
	}
	title, _ := told["text"].(string)
	link := ruleLink
	var found []notifications.Intent
	for _, recipient := range listed(told, "recipients") {
		written, _ := recipient.(string)
		if id, valid := clock.ParseID(written); valid {
			found = append(found, notifications.Intent{
				Recipient: id, Kind: ruleNotice, Title: title, Link: &link, Data: map[string]any{"action": told["action"], "scope": told["scope"]},
				DedupeKey: notifications.EventKey(event, ruleNotice),
			})
		}
	}
	return found, nil
}

func headline(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
	if view.Kind != ruleNotice {
		return "", false
	}
	switch view.Text("action") {
	case created:
		return locale.Pick(actor+" ensinou uma regra à IA", actor+" taught the AI a rule"), true
	case removed:
		return locale.Pick(actor+" apagou uma regra da IA", actor+" removed an AI rule"), true
	}
	return locale.Pick(actor+" mudou uma regra da IA", actor+" changed an AI rule"), true
}
