package followers

import (
	"cmp"
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/followers"
	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/mail"
	"aphel/module"
)

const mostTargets = 200

var sourceKey = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

func headline(view *notifications.View, actor string, locale mail.Locale) (string, bool) {
	written, ok := view.Data["headline"].(map[string]any)
	if view.Kind != activityKind || !ok {
		return "", false
	}
	labels := field.Labels{}
	for language, text := range written {
		if labels[language], ok = text.(string); !ok {
			return "", false
		}
	}
	return strings.ReplaceAll(labels.In(locale.Tag()), "{{actor}}", actor), true
}

func announces(ctx context.Context, kind string) bool {
	if strings.HasSuffix(kind, ".updated") {
		return true
	}
	found, err := module.Extensions[*followers.Source](ctx)
	if err != nil {
		slog.ErrorContext(ctx, "could not read the followed event sources", "error", err)
	}
	return slices.ContainsFunc(found, func(source *followers.Source) bool { return source.Accepts(kind) })
}

func sourceOf(ctx context.Context, kind string) (*followers.Source, error) {
	found, err := module.Extensions[*followers.Source](ctx)
	if err != nil {
		return nil, err
	}
	var chosen *followers.Source
	seen := map[string]bool{}
	for _, source := range found {
		if !sourceKey.MatchString(source.Key) || seen[source.Key] {
			return nil, fault.New(fault.Configuration, "", "invalid or duplicate followed-event source")
		}
		if seen[source.Key] = true; !source.Accepts(kind) {
			continue
		}
		if chosen != nil {
			return nil, fault.New(fault.Configuration, "", "ambiguous followed-event sources")
		}
		chosen = source
	}
	return chosen, nil
}

func signalOf(ctx context.Context, source *followers.Source, event *change.Event) (*followers.Followed, error) {
	if source != nil {
		return source.Signal(event), nil
	}
	prefix, updated := strings.CutSuffix(event.Type, ".updated")
	if event.Record == nil || !updated {
		return nil, nil
	}
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	expected := event.Record.Type
	if entity := registry.Find(expected); entity != nil {
		expected = prefixOf(entity)
	}
	if expected != prefix {
		return nil, nil
	}
	return &followers.Followed{
		Targets: []change.Ref{*event.Record}, Changes: true,
		Headline: field.Localized("{{actor}} changed a record you follow", "{{actor}} alterou um registro que você segue"),
	}, nil
}

func checkSignal(signal *followers.Followed) error {
	if len(signal.Targets) > mostTargets || len(signal.Required) > mostTargets {
		return fault.New(fault.Configuration, "", "followed-event target limit exceeded")
	}
	if body := signal.BodyField; body != nil && !slices.Contains(signal.Required, body.Record) && !slices.Contains(signal.Targets, body.Record) {
		return fault.New(fault.Configuration, "", "followed-event body lacks a readable record requirement")
	}
	slices.SortFunc(signal.Targets, func(left, right change.Ref) int {
		return cmp.Or(cmp.Compare(left.Type, right.Type), cmp.Compare(left.ID, right.ID))
	})
	signal.Targets = slices.Compact(signal.Targets)
	return nil
}

type announcement struct {
	source        *followers.Source
	signal        *followers.Followed
	event         *change.Event
	changes       []change.Field
	circumstances *notifications.Circumstances
	seen          map[string]bool
}

func activityIntents(ctx context.Context, circumstances *notifications.Circumstances, event *change.Event) ([]notifications.Intent, error) {
	source, err := sourceOf(ctx, event.Type)
	if err != nil {
		return nil, err
	}
	signal, err := signalOf(ctx, source, event)
	if err != nil || signal == nil {
		return nil, err
	}
	if err := checkSignal(signal); err != nil {
		return nil, err
	}
	news := &announcement{source: source, signal: signal, event: event, circumstances: circumstances, seen: map[string]bool{}}
	for _, userID := range circumstances.Notified {
		news.seen[userID] = true
	}
	if circumstances.Actor != nil {
		news.seen[*circumstances.Actor] = true
	}
	if signal.Changes {
		news.changes = changesIn(event.Payload)
	}
	var intents []notifications.Intent
	for _, target := range signal.Targets {
		found, err := news.about(ctx, target)
		if err != nil {
			return nil, err
		}
		intents = append(intents, found...)
	}
	return intents, nil
}

func (a *announcement) about(ctx context.Context, target change.Ref) ([]notifications.Intent, error) {
	following, err := a.circumstances.Directory.Followers(ctx, target)
	if err != nil {
		return nil, err
	}
	var intents []notifications.Intent
	for _, userID := range following {
		if a.seen[userID] {
			continue
		}
		intent, err := a.intentFor(ctx, target, userID)
		if err != nil {
			return nil, err
		}
		if intent != nil {
			a.seen[userID] = true
			intents = append(intents, *intent)
		}
	}
	return intents, nil
}

func (a *announcement) mayKnow(ctx context.Context, userID string) (bool, error) {
	for _, required := range a.signal.Required {
		if readable, err := a.circumstances.Directory.CanRead(ctx, userID, required); err != nil || !readable {
			return false, err
		}
	}
	if a.source == nil || a.source.Visible == nil {
		return true, nil
	}
	return a.source.Visible(ctx, userID, a.event)
}

func (a *announcement) intentFor(ctx context.Context, target change.Ref, userID string) (*notifications.Intent, error) {
	title, err := a.circumstances.Directory.VisibleTitle(ctx, userID, target)
	if err != nil || title == nil {
		return nil, err
	}
	if known, err := a.mayKnow(ctx, userID); err != nil || !known {
		return nil, err
	}
	activity := "update"
	if a.source != nil {
		activity = a.source.Key
	}
	data := map[string]any{
		"activity": activity, "headline": a.signal.Headline, "event_type": a.event.Type, "record_type": target.Type, "record_id": target.ID,
	}
	body := a.signal.Body
	if len(a.changes) > 0 {
		items, described, err := describeChanges(ctx, target.Type, userID, a.changes)
		if err != nil || len(items) == 0 {
			return nil, err
		}
		if data["changes"] = items; body == nil {
			body = &described
		}
	}
	if hidden := a.signal.BodyField; hidden != nil {
		policy, err := policyOf(ctx, hidden.Record.Type, userID)
		if err != nil {
			return nil, err
		}
		if policy.Path(hidden.Field) == fields.Hidden {
			body = nil
		}
	}
	return &notifications.Intent{
		Recipient: userID, Kind: activityKind, Title: *title, Body: body, Record: &target, Data: data,
		DedupeKey: notifications.EventKey(a.event, activityKind) + ":" + target.Type + ":" + target.ID,
	}, nil
}

func policyOf(ctx context.Context, kind, userID string) (*fields.Policy, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	entity, err := registry.Require(kind)
	if err != nil {
		return nil, err
	}
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, userID)
	if err != nil {
		return nil, err
	}
	if scope == nil {
		return fields.StrictestPolicy(ctx, entity)
	}
	return fields.PolicyFor(access.With(ctx, scope), scope, entity)
}
