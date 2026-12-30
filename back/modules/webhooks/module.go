package webhooks

import (
	"context"
	"encoding/json"

	"aphel/change"
	"aphel/contracts/notifications"
	"aphel/contracts/privacy"
	contract "aphel/contracts/webhooks"
	"aphel/database"
	"aphel/field"
	"aphel/httpapi"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/modules/webhooks/incoming"
	"aphel/modules/webhooks/outgoing"
	"aphel/outbox"
	"aphel/redaction"
	"aphel/system"
	"aphel/tenant"
)

const (
	disabledNotice = "webhook_endpoint_disabled"
	purgeKind      = "incoming_webhooks.purge"
	maintainKind   = "webhooks.maintenance"
)

var settingsLink = "/integrations/webhooks"

var Module = module.Module{
	Key:         "webhooks",
	Name:        "Webhooks",
	Description: "Outgoing webhooks over the open catalog of public events (signed deliveries, retries, redelivery) and incoming webhooks that create or update records",
	Routes: func(r *httpapi.Group) {
		catalogRoute(r)
		outgoing.Routes(r)
		incoming.Routes(r)
	},
	Tables:    []string{"incoming_webhook_replays", "incoming_webhook_requests", "incoming_webhooks", "webhook_deliveries", "webhook_endpoints"},
	Contracts: []module.Contract{contract.Contract},
	Jobs:      map[string]jobs.Handler{outgoing.DeliverKind: outgoing.Deliver, maintainKind: outgoing.Maintain, purgeKind: incoming.Purge},
	Schedules: []jobs.Schedule{
		{Kind: maintainKind, Cron: "0 */10 * * * *", MaxAttempts: 2},
		{Kind: purgeKind, Cron: "0 25 * * * *", MaxAttempts: 1},
	},
	Consumers: []outbox.Consumer{{Name: "webhooks.outgoing", When: outgoing.Wanted, Consume: outgoing.FanOut}},
	Extensions: []any{
		system.FailureSource(outgoing.Failures),
		notifications.Definition{Kind: disabledNotice, Channels: notifications.Channels, EmailByDefault: true},
		disabledSource, disabledTexts, personalContent, trigger, call, outgoing.Configuration{},
		&module.Reference{Kind: contract.Incoming, Exists: incoming.Exists},
	},
	Migrations: []module.Migration{{Version: 1, Description: "create webhooks", File: "0001_create_webhooks.sql"}},
}

var disabledSource = &notifications.Source{
	Key:     "webhooks",
	Accepts: func(event string) bool { return event == outgoing.EventDisabled },
	Intents: func(_ context.Context, _ *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		var written struct {
			Recipients []string `json:"recipients"`
			URL        string   `json:"url"`
			EndpointID any      `json:"endpoint_id"`
			Failures   any      `json:"consecutive_failures"`
		}
		if json.Unmarshal(event.Payload, &written) != nil {
			return nil, nil
		}
		var intents []notifications.Intent
		for _, recipient := range written.Recipients {
			intents = append(intents, notifications.Intent{
				Recipient: recipient, Kind: disabledNotice, Title: written.URL, DedupeKey: notifications.EventKey(event, disabledNotice), Link: &settingsLink,
				Data: map[string]any{"endpoint_id": written.EndpointID, "consecutive_failures": written.Failures},
			})
		}
		return intents, nil
	},
}

var disabledTexts = &notifications.Texts{
	Headline: func(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
		return locale.Pick("Um webhook foi desativado após falhas seguidas", "A webhook was disabled after repeated failures"), view.Kind == disabledNotice
	},
}

var personalContent = &privacy.Source{
	Key: "webhooks", Labels: field.Localized("Webhook history", "Histórico de webhooks"),
	Available: func(ctx context.Context) (bool, error) {
		db, err := tenant.DB(ctx)
		if err != nil {
			return false, err
		}
		return redaction.TableExists(ctx, db, "webhook_deliveries")
	},
	Redact: func(ctx context.Context, tx *database.Tx, wanted *redaction.Redaction) (int, error) {
		total := 0
		for _, stored := range [][2]string{
			{"webhook_deliveries", "body"}, {"webhook_deliveries", "response_body"},
			{"incoming_webhook_requests", "body"}, {"incoming_webhook_requests", "headers"}, {"incoming_webhook_requests", "results"},
		} {
			updated, err := wanted.Rewrite(ctx, tx, stored[0], stored[1])
			if err != nil {
				return 0, err
			}
			total += updated
		}
		return total, nil
	},
}
