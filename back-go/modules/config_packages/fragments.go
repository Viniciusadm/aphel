package config_packages

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"aphel/contracts/configuration"
	"aphel/module"
)

const (
	wholeKind = "section"
	wholeKey  = "*"
	onlyKey   = "default"
)

type fragment struct {
	section string
	kind    string
	key     string
	value   any
}

func itemID(section, kind, key string) string { return section + ":" + kind + ":" + key }

type fragments map[string]fragment

type layouts map[string]*configuration.FragmentLayout

func loadLayouts(ctx context.Context) (layouts, error) {
	declared, err := module.Extensions[*configuration.FragmentLayout](ctx)
	known := layouts{}
	for _, layout := range declared {
		if known[layout.Section] == nil {
			known[layout.Section] = layout
		}
	}
	return known, err
}

func textOf(entry any, name string) (string, bool) {
	object, _ := entry.(map[string]any)
	text, ok := object[name].(string)
	return text, ok
}

func entryKey(entry any, names []string) (string, bool) {
	parts := make([]string, len(names))
	for index, name := range names {
		text, ok := textOf(entry, name)
		if !ok {
			return "", false
		}
		parts[index] = text
	}
	return strings.Join(parts, "."), true
}

func entriesAt(content any, path string) any {
	if object, ok := content.(map[string]any); ok && path != "" {
		if entries, present := object[path]; present {
			return entries
		}
	}
	return content
}

func (l layouts) split(sections map[string]any) fragments {
	found := fragments{}
	for section, content := range sections {
		if content == nil {
			continue
		}
		add := func(kind, key string, value any) {
			found[itemID(section, kind, key)] = fragment{section, kind, key, value}
		}
		layout := l[section]
		switch {
		case layout == nil:
			add(wholeKind, wholeKey, content)
		case layout.Nested != nil:
			splitNested(layout.Nested, content, add)
		default:
			splitCollections(layout.Collections, content, add)
		}
	}
	return found
}

func splitCollections(collections []configuration.FragmentCollection, content any, add func(kind, key string, value any)) {
	for _, collection := range collections {
		entries := entriesAt(content, collection.Path)
		if len(collection.Fields) == 0 {
			add(collection.Kind, onlyKey, entries)
			continue
		}
		listed, _ := entries.([]any)
		for _, entry := range listed {
			if key, keyed := entryKey(entry, collection.Fields); keyed {
				add(collection.Kind, key, entry)
			}
		}
	}
}

func splitNested(nested *configuration.NestedFragments, content any, add func(kind, key string, value any)) {
	parents, _ := content.([]any)
	for _, parent := range parents {
		key, keyed := textOf(parent, "key")
		if !keyed {
			continue
		}
		own := maps.Clone(parent.(map[string]any))
		children, _ := own[nested.Children].([]any)
		delete(own, nested.Children)
		add(nested.Parent, key, own)
		for _, child := range children {
			if childKey, keyed := textOf(child, "key"); keyed {
				add(nested.Child, key+"."+childKey, child)
			}
		}
	}
}

func (f fragments) hash(sections map[string]any, id, section string) (string, error) {
	found, known := f[id]
	if !known {
		found, known = f[itemID(section, wholeKind, wholeKey)]
	}
	if known {
		return digest(found.value)
	}
	if content := sections[section]; content != nil {
		return digest(content)
	}
	return "", nil
}

func (l layouts) replace(sections map[string]any, target fragment, local *fragment) {
	content, present := sections[target.section]
	if !present {
		return
	}
	layout := l[target.section]
	if layout != nil && layout.Nested != nil {
		sections[target.section] = replaceNested(layout.Nested, content, target, local)
		return
	}
	if layout != nil {
		for _, collection := range layout.Collections {
			if collection.Kind != target.kind || len(collection.Fields) == 0 {
				continue
			}
			keyOf := func(entry any) (string, bool) { return entryKey(entry, collection.Fields) }
			if collection.Path == "" {
				sections[target.section] = replaceEntry(content, target.key, keyOf, local)
				return
			}
			if object, ok := content.(map[string]any); ok && object[collection.Path] != nil {
				object = maps.Clone(object)
				object[collection.Path] = replaceEntry(object[collection.Path], target.key, keyOf, local)
				sections[target.section] = object
			}
			return
		}
	}
	if local == nil {
		delete(sections, target.section)
		return
	}
	sections[target.section] = local.value
}

func replaceEntry(entries any, key string, keyOf func(any) (string, bool), local *fragment) any {
	listed, ok := entries.([]any)
	place := slices.IndexFunc(listed, func(entry any) bool {
		found, keyed := keyOf(entry)
		return keyed && found == key
	})
	if !ok || place < 0 {
		return entries
	}
	listed = slices.Clone(listed)
	if local == nil {
		return slices.Delete(listed, place, place+1)
	}
	listed[place] = local.value
	return listed
}

func replaceNested(nested *configuration.NestedFragments, content any, target fragment, local *fragment) any {
	plainKey := func(entry any) (string, bool) { return textOf(entry, "key") }
	parents, _ := content.([]any)
	parentKey, childKey, _ := strings.Cut(target.key, ".")
	if target.kind == nested.Parent {
		parentKey = target.key
	}
	place := slices.IndexFunc(parents, func(entry any) bool {
		found, keyed := plainKey(entry)
		return keyed && found == parentKey
	})
	if place < 0 {
		return content
	}
	current := parents[place].(map[string]any)
	var renewed *fragment
	switch {
	case target.kind == nested.Child && current[nested.Children] != nil:
		parent := maps.Clone(current)
		parent[nested.Children] = replaceEntry(current[nested.Children], childKey, plainKey, local)
		renewed = &fragment{value: parent}
	case target.kind != nested.Parent:
		return content
	case local != nil:
		renewed = local
		if own, ok := local.value.(map[string]any); ok && current[nested.Children] != nil {
			own = maps.Clone(own)
			own[nested.Children] = current[nested.Children]
			renewed = &fragment{value: own}
		}
	}
	return replaceEntry(content, parentKey, plainKey, renewed)
}

func packageChanges(previous, proposed any) []configuration.Change {
	before, wasObject := previous.(map[string]any)
	after, isObject := proposed.(map[string]any)
	if !wasObject || !isObject {
		if reflect.DeepEqual(previous, proposed) {
			return []configuration.Change{}
		}
		return []configuration.Change{{Property: "value", Current: previous, Proposed: proposed}}
	}
	every := maps.Clone(before)
	maps.Copy(every, after)
	changes := []configuration.Change{}
	for _, property := range sorted(every) {
		if !reflect.DeepEqual(before[property], after[property]) {
			changes = append(changes, configuration.Change{Property: property, Current: before[property], Proposed: after[property]})
		}
	}
	return changes
}
