package timeline

import (
	"context"
	"slices"
	"strings"

	"aphel/contracts/timeline"
	"aphel/fault"
	"aphel/module"
)

const (
	recordChange = "record_change"
	otherEvents  = "event"
)

var recordVerbs = []string{"created", "updated", "deleted", "restored", "archived", "unarchived", "purged"}

func contributed(sources []*timeline.Source, declared []timeline.Kind) []timeline.Kind {
	var kinds []timeline.Kind
	for _, source := range sources {
		kinds = append(kinds, source.Kinds...)
	}
	return append(kinds, declared...)
}

func catalog(ctx context.Context) ([]timeline.Kind, error) {
	sources, err := module.Extensions[*timeline.Source](ctx)
	if err != nil {
		return nil, err
	}
	declared, err := module.Extensions[timeline.Kind](ctx)
	if err != nil {
		return nil, err
	}
	kinds := contributed(sources, declared)
	slices.SortFunc(kinds, func(left, right timeline.Kind) int { return strings.Compare(left.Key, right.Key) })
	var assigned []string
	for index, kind := range kinds {
		if !timeline.ValidKind(kind.Key) {
			return nil, fault.New(fault.Configuration, "", "invalid timeline kind")
		}
		if index > 0 && kinds[index-1].Key == kind.Key {
			return nil, fault.New(fault.Configuration, "", "duplicate timeline kind")
		}
		if kind.Key != recordChange {
			assigned = append(assigned, kind.Events...)
		}
	}
	for index := range kinds {
		if kinds[index].Key == recordChange {
			changes, err := changesOfRecords(ctx, assigned)
			if err != nil {
				return nil, err
			}
			kinds[index].Events = append(changes, kinds[index].Events...)
		}
	}
	return kinds, nil
}

func changesOfRecords(ctx context.Context, assigned []string) ([]string, error) {
	registry, err := module.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var events []string
	for _, entity := range registry.All() {
		_, enabled, err := module.EnabledEntity(ctx, entity.Type)
		if err != nil {
			return nil, err
		}
		if !enabled {
			continue
		}
		for _, verb := range recordVerbs {
			if event := entity.Events(verb); !slices.Contains(assigned, event) {
				events = append(events, event)
			}
		}
	}
	return events, nil
}

func hiddenPrefixes(ctx context.Context) ([]string, error) {
	sources, err := module.AllExtensions[*timeline.Source](ctx)
	if err != nil {
		return nil, err
	}
	declared, err := module.AllExtensions[timeline.Kind](ctx)
	if err != nil {
		return nil, err
	}
	var hidden []string
	for _, kind := range contributed(sources, declared) {
		hidden = append(hidden, kind.HiddenPrefixes...)
	}
	return hidden, nil
}

func selectsEvents(kind timeline.Kind) bool { return len(kind.Events)+len(kind.Prefixes) > 0 }

func kindOfEvent(event string, kinds []timeline.Kind) string {
	for _, kind := range kinds {
		if slices.Contains(kind.Events, event) {
			return kind.Key
		}
	}
	for _, kind := range kinds {
		if slices.ContainsFunc(kind.Prefixes, func(prefix string) bool { return strings.HasPrefix(event, prefix) }) {
			return kind.Key
		}
	}
	return otherEvents
}
