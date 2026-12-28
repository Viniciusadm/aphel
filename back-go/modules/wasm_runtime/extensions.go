package wasm_runtime

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/dashboard"
	"aphel/contracts/notifications"
	"aphel/contracts/privacy"
	"aphel/database"
	"aphel/module"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/guest"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/modules/wasm_runtime/setup"
	"aphel/payload"
)

const largestWidgetSettings = 16 << 10

type runtime struct{}

var _ module.Runtime = runtime{}

func (runtime) Extensions(ctx context.Context, _ *database.DB) ([]any, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	current, err := catalog.Current(ctx)
	if err != nil {
		slog.WarnContext(ctx, "runtime plugins are unavailable", "error", err)
		return nil, nil
	}
	var found []any
	provided := map[string]bool{}
	for _, plugin := range current.Plugins {
		for _, emitted := range plugin.Manifest.Emits {
			found = append(found, publicEvent(plugin.Manifest, &emitted))
		}
		if !plugin.HasBackend() {
			continue
		}
		held := setup.HeldModules(app, plugin.Manifest)
		for _, operation := range guest.ProvidedOperations(plugin) {
			owner := setup.OperationOwner(app, operation.Key)
			if provided[operation.Key] || owner != "" && !slices.Contains(held, owner) {
				slog.WarnContext(ctx, "operation already provided; skipped", "plugin", plugin.Key, "operation", operation.Key)
				continue
			}
			provided[operation.Key] = true
			found = append(found, operation)
		}
	}
	return found, nil
}

func publicEvent(plugin *manifest.Manifest, emitted *manifest.Emit) change.PublicEvent {
	description := emitted.Label
	if emitted.Description != nil {
		description = *emitted.Description
	}
	return change.PublicEvent{
		Type: plugin.EventType(emitted.Name), Resource: change.PublicResource{Key: manifest.EventPrefix + plugin.Key, Payload: true},
		Description: description, Verbatim: true,
	}
}

func notificationKinds(ctx context.Context) ([]notifications.Definition, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	var kinds []notifications.Definition
	for _, plugin := range current.Plugins {
		for _, known := range plugin.Manifest.Notifications {
			kind := notifications.Definition{
				Kind: guest.NoticeKind(plugin.Key, known.Name), Channels: []notifications.Channel{}, EmailByDefault: known.EmailDefault, PushByDefault: known.PushDefault,
			}
			for _, channel := range []notifications.Channel{notifications.InApp, notifications.Email, notifications.Push} {
				if slices.Contains(known.Channels, string(channel)) {
					kind.Channels = append(kind.Channels, channel)
				}
			}
			kinds = append(kinds, kind)
		}
	}
	return kinds, nil
}

func contributions(ctx context.Context, point string) ([]module.Contribution, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	var found []module.Contribution
	for _, plugin := range current.Plugins {
		for index := range plugin.Manifest.Contribute {
			known := &plugin.Manifest.Contribute[index]
			if known.Point != point {
				continue
			}
			data, err := payload.Encode(known.Data)
			if err != nil {
				return nil, err
			}
			contributed := module.Contribution{Plugin: plugin.Key, Point: point, Name: known.Name, Source: plugin.Key, Data: data}
			if known.Title != nil {
				contributed.Title = *known.Title
			}
			contributed.Call = func(ctx context.Context, input any) (json.RawMessage, error) {
				content, err := payload.Encode(input)
				if err != nil {
					return nil, err
				}
				return guest.OnContribution(ctx, plugin, point, known.Name, content)
			}
			found = append(found, contributed)
		}
	}
	return found, nil
}

func widgets(ctx context.Context) ([]*dashboard.Widget, error) {
	current, err := catalog.Current(ctx)
	if err != nil {
		return nil, err
	}
	var found []*dashboard.Widget
	for _, plugin := range current.Plugins {
		if plugin.HasBackend() {
			for index := range plugin.Manifest.Widgets {
				found = append(found, widget(plugin, &plugin.Manifest.Widgets[index]))
			}
		}
	}
	return found, nil
}

func widget(plugin *catalog.Plugin, declared *manifest.Widget) *dashboard.Widget {
	defaults, _ := declared.DefaultSettings.(map[string]any)
	built := &dashboard.Widget{
		Key: guest.NoticeKind(plugin.Key, declared.Name), Title: declared.Title, Category: declared.Category, Size: dashboard.Size(declared.Size),
		IgnoresPeriod: !declared.UsesPeriod, Defaults: defaults,
	}
	if built.Category == "" {
		built.Category = "plugins"
	}
	if !slices.Contains(built.Size.Choices(), declared.Size) {
		built.Size = dashboard.Medium
	}
	if declared.Permission != nil {
		built.Permissions = []access.Permission{access.Permission(*declared.Permission)}
	}
	built.Normalize = func(settings *dashboard.Settings) { settings.Keep(largestWidgetSettings, defaults) }
	built.Data = func(ctx context.Context, view *dashboard.View, settings map[string]any) (any, error) {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		written, err := payload.Encode(settings)
		if err != nil {
			return nil, err
		}
		return guest.OnWidget(ctx, plugin, declared.Name, &guest.WidgetRequest{
			Settings: string(written), From: clock.Offset(view.Period.Starts), To: clock.Offset(view.Period.Ends), Timezone: view.Zone.String(), Actor: guest.ActorIn(scope),
		})
	}
	return built
}

type subjectRecord struct {
	Type string `json:"record_type"`
	ID   string `json:"id"`
}

func dataSubjects(ctx context.Context, request *privacy.SubjectRequest) []privacy.SubjectOutcome {
	current, err := catalog.Current(ctx)
	if err != nil {
		return []privacy.SubjectOutcome{{Source: "plugins", Err: err}}
	}
	known := []subjectRecord{}
	for _, one := range request.Records {
		known = append(known, subjectRecord{one.Type, one.ID})
	}
	input := map[string]any{"request_id": request.ID, "action": request.Action, "records": known}
	outcomes := []privacy.SubjectOutcome{}
	for _, plugin := range current.Plugins {
		if plugin.Manifest.Privacy.SubjectData {
			answered, err := guest.OnDataSubject(ctx, plugin, request.ID, string(request.Action), input)
			outcomes = append(outcomes, privacy.SubjectOutcome{Source: plugin.Key, Data: answered, Err: err})
		}
	}
	return outcomes
}
