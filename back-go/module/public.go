package module

import (
	"slices"
	"strings"

	"aphel/change"
)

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
