package module

import (
	"context"
	"slices"
	"strings"

	"aphel/change"
)

type PublicPath string

func (a *App) PublicEvents() []change.PublicEvent {
	var catalog []change.PublicEvent
	for _, declared := range a.modules {
		catalog = append(catalog, declared.Public...)
	}
	return catalog
}

func (a *App) PublicEvent(kind string) (change.PublicEvent, bool) {
	for _, declared := range a.modules {
		if at := slices.IndexFunc(declared.Public, func(known change.PublicEvent) bool { return known.Type == kind }); at >= 0 {
			return declared.Public[at], true
		}
	}
	at := strings.LastIndexByte(kind, '.')
	if at < 0 || !a.Custom(kind[:at]) {
		return change.PublicEvent{}, false
	}
	found := slices.IndexFunc(change.CustomEvents, func(known change.PublicEvent) bool { return strings.HasSuffix(known.Type, kind[at:]) })
	if found < 0 {
		return change.PublicEvent{}, false
	}
	return change.CustomEvents[found], true
}

func PublicEvents(ctx context.Context) ([]change.PublicEvent, error) {
	app, err := From(ctx)
	if err != nil {
		return nil, err
	}
	added, err := Extensions[change.PublicEvent](ctx)
	return append(app.PublicEvents(), added...), err
}

func FindPublicEvent(ctx context.Context, kind string) (change.PublicEvent, bool, error) {
	app, err := From(ctx)
	if err != nil {
		return change.PublicEvent{}, false, err
	}
	if known, ok := app.PublicEvent(kind); ok {
		return known, true, nil
	}
	added, err := Extensions[change.PublicEvent](ctx)
	at := slices.IndexFunc(added, func(known change.PublicEvent) bool { return known.Type == kind })
	if err != nil || at < 0 {
		return change.PublicEvent{}, false, err
	}
	return added[at], true, nil
}
