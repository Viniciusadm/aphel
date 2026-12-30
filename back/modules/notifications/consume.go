package notifications

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/notifications"
	"aphel/module"
)

const (
	automationSkipped = "automation.run_skipped"
	userActor         = "user"
	tokenActor        = "api_token"
)

func ownEvent(kind string) bool { return kind == automation.EventMessage || kind == automationSkipped }

func sources(ctx context.Context) ([]*notifications.Source, error) {
	found, err := module.Extensions[*notifications.Source](ctx)
	slices.SortStableFunc(found, func(left, right *notifications.Source) int { return cmp.Compare(left.Order, right.Order) })
	return found, err
}

func wantedBySources(ctx context.Context, kind string) bool {
	found, err := sources(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the notification sources", "error", err)
		return false
	}
	return slices.ContainsFunc(found, func(source *notifications.Source) bool { return source.Wants(ctx, kind) })
}

func consume(ctx context.Context, event change.Event) error {
	actor := event.Actor.ID
	var err error
	switch event.Actor.Kind {
	case userActor:
	case tokenActor:
		if actor, err = findTokenOwner(ctx, *event.Actor.ID); err != nil {
			return err
		}
	default:
		actor = nil
	}
	intents := automationIntents(&event)
	found, err := sources(ctx)
	if err != nil {
		return err
	}
	for _, source := range found {
		if !source.Wants(ctx, event.Type) {
			continue
		}
		circumstances := &notifications.Circumstances{Directory: directory{}, Actor: actor}
		for _, intent := range intents {
			circumstances.Notified = append(circumstances.Notified, intent.Recipient)
		}
		more, err := source.Intents(ctx, circumstances, &event)
		if err != nil {
			return err
		}
		intents = append(intents, more...)
	}
	for _, intent := range intents {
		intent.ActorID = actor
		if _, err := (delivery{}).Dispatch(ctx, intent); err != nil {
			return err
		}
	}
	return nil
}

type automationPayload struct {
	Recipients []any   `json:"recipients"`
	Channel    any     `json:"channel"`
	Title      any     `json:"title"`
	Body       *string `json:"body"`
	Name       any     `json:"name"`
}

func automationIntents(event *change.Event) []notifications.Intent {
	if !ownEvent(event.Type) {
		return nil
	}
	var payload automationPayload
	members := map[string]any{}
	if json.Unmarshal(event.Payload, &payload) != nil || json.Unmarshal(event.Payload, &members) != nil {
		return nil
	}
	pattern := notifications.Intent{Kind: notifications.AutomationMessage, Body: payload.Body, Record: event.Record}
	pattern.Title, _ = payload.Title.(string)
	reported := []string{"automation_id", "run_id"}
	switch {
	case event.Type == automationSkipped:
		pattern.Kind, pattern.Body, pattern.Record = notifications.AutomationSkipped, nil, nil
		pattern.Title, _ = payload.Name.(string)
		reported = append(reported, "reason", "record_type", "record_id")
		if id, _ := members["automation_id"].(string); id != "" {
			link := "/settings/automations/" + id
			pattern.Link = &link
		}
	case payload.Channel == string(notifications.Email):
		pattern.Kind = notifications.AutomationEmail
	}
	pattern.DedupeKey, pattern.Data = notifications.EventKey(event, pattern.Kind), map[string]any{}
	for _, name := range reported {
		pattern.Data[name] = members[name]
	}
	var intents []notifications.Intent
	for _, recipient := range payload.Recipients {
		written, _ := recipient.(string)
		id, valid := clock.ParseID(written)
		if valid && !slices.ContainsFunc(intents, func(known notifications.Intent) bool { return known.Recipient == id }) {
			pattern.Recipient = id
			intents = append(intents, pattern)
		}
	}
	return intents
}
