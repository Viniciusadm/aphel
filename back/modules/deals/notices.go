package deals

import (
	"context"
	"encoding/json"

	"aphel/change"
	"aphel/contracts/deals"
	"aphel/contracts/followers"
	"aphel/contracts/notifications"
	"aphel/contracts/timeline"
	"aphel/contracts/workflow"
	"aphel/field"
	"aphel/mail"
	"aphel/outbox"
)

const (
	noticeAssigned = "deal_assigned"
	noticeStage    = "deal_stage_changed"
	noticeMember   = "deal_team_member_added"
)

var noticeKinds = []any{
	notifications.Definition{Kind: noticeAssigned, Channels: notifications.Channels, EmailByDefault: true, PushByDefault: true},
	notifications.Definition{Kind: noticeStage, Channels: notifications.Channels},
	notifications.Definition{Kind: noticeMember, Channels: notifications.Channels, PushByDefault: true},
}

func stageNamed(content json.RawMessage, side string) string {
	var written map[string]json.RawMessage
	var stage workflow.Ref
	if json.Unmarshal(content, &written) == nil {
		_ = json.Unmarshal(written[side], &stage)
	}
	return stage.Name
}

func newOwner(content json.RawMessage) string {
	var written struct {
		New *struct {
			ID string `json:"id"`
		} `json:"new"`
	}
	if json.Unmarshal(content, &written) != nil || written.New == nil {
		return ""
	}
	return written.New.ID
}

var noticeSource = &notifications.Source{
	Key:     "deals",
	Accepts: func(event string) bool { return event == deals.Created || event == ownerEvent || event == stageEvent },
	Intents: func(ctx context.Context, around *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
		if event.Record == nil {
			return nil, nil
		}
		intent := notifications.Intent{Kind: noticeAssigned, Record: event.Record, Title: notifications.PayloadText(event.Payload, titleField)}
		if event.Type == ownerEvent {
			if intent.Recipient = newOwner(event.Payload); intent.Recipient == "" {
				return nil, nil
			}
		}
		if event.Type == stageEvent {
			from, to := stageNamed(event.Payload, "from"), stageNamed(event.Payload, "to")
			intent.Kind, intent.Body, intent.Data = noticeStage, new(from+" → "+to), map[string]any{"from": from, "to": to}
		}
		summary, err := around.Directory.RecordSummary(ctx, *event.Record)
		if err != nil {
			return nil, err
		}
		if summary != nil {
			intent.Title = summary.Title
			if intent.Recipient == "" && summary.OwnerID != nil {
				intent.Recipient = *summary.OwnerID
			}
		}
		if intent.Recipient == "" {
			return nil, nil
		}
		intent.DedupeKey = notifications.EventKey(event, intent.Kind)
		return []notifications.Intent{intent}, nil
	},
}

var noticeTexts = &notifications.Texts{Headline: func(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
	switch view.Kind {
	case noticeAssigned:
		return actor + locale.Pick(" atribuiu uma oportunidade a você", " assigned you a deal"), true
	case noticeStage:
		return actor + locale.Pick(" mudou a etapa de uma oportunidade sua", " changed the stage of one of your deals"), true
	}
	return "", false
}}

var teamConsumer = outbox.Consumer{Name: "deals.team_notifications", Accepts: func(event string) bool { return event == memberAdded }, Consume: welcomeMember}

func welcomeMember(ctx context.Context, event change.Event) error {
	recipient := notifications.PayloadText(event.Payload, "user_id")
	if event.Record == nil || event.Record.Type != kind || recipient == "" {
		return nil
	}
	known, err := targetOf(ctx, event.Record.ID)
	if err != nil || known == nil {
		return err
	}
	intent := notifications.Intent{
		Recipient: recipient, Kind: noticeMember, Title: "Você entrou na equipe da oportunidade " + known.Title, DedupeKey: notifications.EventKey(&event, noticeMember), Record: event.Record,
		Data: map[string]any{"deal_id": event.Record.ID, "deal_title": known.Title, "role_name": nil, "credit_percent": nil},
	}
	if event.Actor.Kind == "user" {
		intent.ActorID = event.Actor.ID
	}
	if role := notifications.PayloadText(event.Payload, "role_name"); role != "" {
		intent.Body, intent.Data["role_name"] = &role, role
	}
	if share := notifications.PayloadText(event.Payload, "credit_percent"); share != "" {
		intent.Data["credit_percent"] = share
	}
	_, err = notifications.Dispatch(ctx, intent)
	return err
}

var followedSource = &followers.Source{
	Key:     "deals",
	Accepts: func(event string) bool { return event == stageEvent },
	Signal: func(event *change.Event) *followers.Followed {
		signal := &followers.Followed{
			Headline: field.Localized("{{actor}} changed a record you follow", "{{actor}} alterou um registro que você segue"), Changes: true,
		}
		if event.Record != nil {
			signal.Targets = []change.Ref{*event.Record}
		}
		return signal
	},
}

var stageHistory = timeline.Kind{Key: "deal_stage", Labels: field.Localized("Stages", "Etapas"), Events: []string{stageEvent}}

var dealHistory = timeline.Kind{
	Key: "deal_change", Labels: field.Localized("Deal changes", "Alterações de oportunidades"),
	Events: []string{amountEvent, ownerEvent, expectedEvent, deals.Won, deals.Lost, deals.Reopened},
}
