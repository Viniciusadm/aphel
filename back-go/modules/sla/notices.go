package sla

import (
	"context"

	"aphel/change"
	"aphel/contracts/notifications"
	contract "aphel/contracts/sla"
	"aphel/mail"
	"aphel/payload"
)

const (
	atRisk = "sla_at_risk"
	missed = "sla_breached"
)

func announces(event string) bool { return event == contract.Warned || event == contract.Broken }

func intents(ctx context.Context, circumstances *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	kind := missed
	if event.Type == contract.Warned {
		if notifications.PayloadText(event.Payload, "level") != contract.Critical {
			return nil, nil
		}
		kind = atRisk
	}
	if event.Record == nil {
		return nil, nil
	}
	summary, err := circumstances.Directory.RecordSummary(ctx, *event.Record)
	if err != nil || summary == nil || summary.OwnerID == nil {
		return nil, err
	}
	var data map[string]any
	if err := payload.DecodeValues(event.Payload, &data, "SLA event"); err != nil {
		return nil, err
	}
	return []notifications.Intent{{
		Recipient: *summary.OwnerID, Kind: kind, Title: summary.Title, Record: event.Record, Data: data, DedupeKey: notifications.EventKey(event, kind),
	}}, nil
}

func headline(view *notifications.View, _ string, locale mail.Locale) (string, bool) {
	switch view.Kind {
	case atRisk:
		return locale.Pick("Um prazo de um registro seu está perto de vencer", "A deadline of one of your records is about to expire"), true
	case missed:
		return locale.Pick("Um prazo de um registro seu venceu", "A deadline of one of your records expired"), true
	}
	return "", false
}
