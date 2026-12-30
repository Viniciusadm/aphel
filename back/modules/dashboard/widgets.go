package dashboard

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"aphel/access"
	"aphel/contracts/dashboard"
	"aphel/fault"
	"aphel/module"
)

const (
	invalidSettings = "invalid widget settings"

	pendingSources = "pending"
	summarySources = "summary"
)

var widgetKey = regexp.MustCompile(`^[a-z_.]{1,64}$`)

type catalog []*dashboard.Widget

func loadWidgets(ctx context.Context) (catalog, error) {
	declared, err := module.Extensions[*dashboard.Widget](ctx)
	if err != nil {
		return nil, err
	}
	sources, err := module.Extensions[dashboard.WidgetSource](ctx)
	if err != nil {
		return nil, err
	}
	offered := slices.Clone(declared)
	for _, source := range sources {
		more, err := source(ctx)
		if err != nil {
			return nil, err
		}
		offered = append(offered, more...)
	}
	var known catalog
	for _, widget := range offered {
		if !widgetKey.MatchString(widget.Key) || known.find(widget.Key) != nil {
			slog.ErrorContext(ctx, "dashboard widget skipped", "widget", widget.Key)
			continue
		}
		known = append(known, widget)
	}
	return known, nil
}

func (c catalog) find(key string) *dashboard.Widget {
	for _, widget := range c {
		if widget.Key == key {
			return widget
		}
	}
	return nil
}

func isAvailable(ctx context.Context, scope *access.Scope, widget *dashboard.Widget) (bool, error) {
	if widget.Available != nil {
		return widget.Available(ctx, scope)
	}
	return !slices.ContainsFunc(widget.Permissions, func(permission access.Permission) bool { return !scope.Has(permission) }), nil
}

func (c catalog) available(ctx context.Context, scope *access.Scope) (catalog, error) {
	var seen catalog
	for _, widget := range c {
		allowed, err := isAvailable(ctx, scope, widget)
		if err != nil {
			return nil, err
		}
		if allowed {
			seen = append(seen, widget)
		}
	}
	return seen, nil
}

func seenWidgets(ctx context.Context) (catalog, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	known, err := loadWidgets(ctx)
	if err != nil {
		return nil, err
	}
	return known.available(ctx, scope)
}

func normalized(widget *dashboard.Widget, written any) (map[string]any, fault.Problems) {
	settings := dashboard.ReadSettings(written)
	if len(settings.Problems) > 0 {
		return nil, settings.Problems
	}
	if widget.Normalize != nil {
		widget.Normalize(settings)
	}
	return settings.Finish()
}

func defaults(widget *dashboard.Widget) any {
	if widget.Defaults == nil {
		return map[string]any{}
	}
	return widget.Defaults
}

func sizeOf(widget *dashboard.Widget) dashboard.Size {
	if widget.Size == "" {
		return dashboard.Medium
	}
	return widget.Size
}

type descriptor struct {
	Key         string              `json:"key"`
	Title       string              `json:"title"`
	Category    string              `json:"category"`
	Permissions []access.Permission `json:"required_permissions"`
	Size        dashboard.Size      `json:"default_size"`
	UsesPeriod  bool                `json:"uses_period"`
	Defaults    any                 `json:"default_settings"`
	DisplaySafe bool                `json:"display_safe"`
}

func describedWidgets(ctx context.Context) ([]descriptor, error) {
	seen, err := seenWidgets(ctx)
	described := make([]descriptor, len(seen))
	for index, widget := range seen {
		described[index] = descriptor{
			widget.Key, widget.Title, widget.Category, append([]access.Permission{}, widget.Permissions...), sizeOf(widget), !widget.IgnoresPeriod, defaults(widget), widget.DisplaySafe,
		}
	}
	return described, err
}

func sourcesOf(ctx context.Context, scope *access.Scope, collection string) ([]*dashboard.Source, error) {
	declared, err := module.Extensions[*dashboard.Source](ctx)
	if err != nil {
		return nil, err
	}
	sources := slices.DeleteFunc(slices.Clone(declared), func(source *dashboard.Source) bool {
		return source.Collection != collection || !source.Available(scope)
	})
	slices.SortFunc(sources, func(left, right *dashboard.Source) int { return strings.Compare(left.Key, right.Key) })
	return sources, nil
}

func hasSources(collection string) func(context.Context, *access.Scope) (bool, error) {
	return func(ctx context.Context, scope *access.Scope) (bool, error) {
		sources, err := sourcesOf(ctx, scope, collection)
		return len(sources) > 0, err
	}
}

type sourceSection struct {
	Key  string `json:"key"`
	Data any    `json:"data"`
}

type sections struct {
	Sections []sourceSection `json:"sections"`
}

func collected(collection string) func(context.Context, *dashboard.View, map[string]any) (any, error) {
	return func(ctx context.Context, view *dashboard.View, settings map[string]any) (any, error) {
		scope, err := access.From(ctx)
		if err != nil {
			return nil, err
		}
		sources, err := sourcesOf(ctx, scope, collection)
		if err != nil {
			return nil, err
		}
		found := sections{make([]sourceSection, len(sources))}
		for index, source := range sources {
			data, err := source.Data(ctx, view, settings)
			if err != nil {
				return nil, err
			}
			found.Sections[index] = sourceSection{source.Key, data}
		}
		return found, nil
	}
}

var pendingWidget = &dashboard.Widget{
	Key: "pending_center", Title: "Pending work", Category: "overview", Order: new(20), IgnoresPeriod: true,
	Defaults: map[string]any{"stale_days": 14, "only_mine": true, "limit": 5},
	Normalize: func(settings *dashboard.Settings) {
		settings.Integer("stale_days", 14, 1, 365)
		settings.Boolean("only_mine", true)
		settings.Integer("limit", 5, 1, 20)
	},
	Available: hasSources(pendingSources), Data: collected(pendingSources),
}

var summaryWidget = &dashboard.Widget{
	Key: "report_totals", Title: "Summary", Category: "overview", Order: new(40), Size: dashboard.Large,
	Available: hasSources(summarySources), Data: collected(summarySources),
}

const usualEvents = 15

func readActivity(settings *dashboard.Settings) int {
	return int(settings.Integer("limit", usualEvents, 5, 50))
}

var activityWidget = &dashboard.Widget{
	Key: "recent_activity", Title: "Recent activity", Category: "history", Order: new(30), IgnoresPeriod: true,
	Defaults:  map[string]any{"limit": usualEvents},
	Normalize: func(settings *dashboard.Settings) { readActivity(settings) },
	Available: func(ctx context.Context, scope *access.Scope) (bool, error) {
		readable, err := readableTypes(ctx, scope)
		return len(readable) > 0, err
	},
	Data: recentActivity,
}

type recentItems struct {
	Items []*Event `json:"items"`
}

func recentActivity(ctx context.Context, view *dashboard.View, written map[string]any) (any, error) {
	settings := dashboard.ReadSettings(written)
	request := &eventsRequest{limit: readActivity(settings)}
	if _, problems := settings.Finish(); len(problems) > 0 {
		return nil, problems.Failure(invalidSettings)
	}
	if view.Subject != nil {
		request.actors = append([]string{}, view.Subject.Members...)
	}
	page, err := recentEvents(ctx, request)
	if err != nil {
		return nil, err
	}
	return recentItems{append([]*Event{}, page.events...)}, nil
}
