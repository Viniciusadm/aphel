package site

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"aphel/contracts/site"
	"aphel/modules/site/blocks"
	"aphel/sitepack"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

type named = map[string]value.Value

var functions = map[string]minijinja.FunctionFunc{
	"theme_asset": themeAsset, "island": islandTag, "url_for": urlFor, "site_path": sitePath, "embed": embedded, "site_list": siteList,
}

func needed(args []value.Value, most int) error {
	switch {
	case len(args) < most:
		return errors.New("missing argument")
	case len(args) > most:
		return errors.New("too many arguments")
	}
	return nil
}

func unknownArguments(kwargs named, allowed ...string) error {
	for _, key := range sortedKeys(kwargs) {
		if !slices.Contains(allowed, key) {
			return fmt.Errorf("too many arguments: unknown keyword argument '%s'", key)
		}
	}
	return nil
}

func pageOwner(state *minijinja.State) string {
	owner, _ := state.Lookup("page").GetAttr("owner").AsString()
	return owner
}

func contains(list value.Value, wanted string) bool {
	if absent(list) {
		return false
	}
	return slices.ContainsFunc(list.Iter(), func(item value.Value) bool {
		text, isText := item.AsString()
		return isText && text == wanted
	})
}

var attributes = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "'", "&#39;", "<", "&lt;", ">", "&gt;")

func islandTag(state *minijinja.State, args []value.Value, kwargs named) (value.Value, error) {
	if err := needed(args, 1); err != nil {
		return value.Undefined(), err
	}
	owner, name := pageOwner(state), written(args[0])
	foreign := false
	if other, island, qualified := strings.Cut(name, ":"); qualified {
		foreign, owner, name = other != owner, other, island
	}
	if !contains(state.Lookup("__site_islands").GetAttr(owner), name) {
		if foreign {
			return value.FromString(""), nil
		}
		return value.Undefined(), fmt.Errorf("island: %s has no site/islands/%s.js", owner, name)
	}
	properties := object{}
	for key, given := range kwargs {
		properties[key] = untemplated(given)
	}
	encoded, err := blocks.Encode(properties)
	if err != nil {
		return value.Undefined(), fmt.Errorf("island props: %w", err)
	}
	return value.FromSafeString(fmt.Sprintf(`<div data-island="%s:%s" data-props="%s"></div>`,
		attributes.Replace(owner), attributes.Replace(name), attributes.Replace(encoded))), nil
}

func sitePath(state *minijinja.State, args []value.Value, _ named) (value.Value, error) {
	if err := needed(args, 1); err != nil {
		return value.Undefined(), err
	}
	path := strings.TrimSpace(written(args[0]))
	if !onSite(path) {
		return value.FromString(path), nil
	}
	first := strings.TrimLeft(path, "/")
	if end := strings.IndexAny(first, "/?#"); end >= 0 {
		first = first[:end]
	}
	shown, place := state.Lookup("site"), "prefix"
	if contains(shown.GetAttr("tools"), first) {
		place = "mount"
	}
	prefix, _ := shown.GetAttr(place).AsString()
	return value.FromString(prefix + path), nil
}

func embedded(_ *minijinja.State, args []value.Value, _ named) (value.Value, error) {
	if err := needed(args, 2); err != nil {
		return value.Undefined(), err
	}
	key := written(args[1])
	if !site.ValidEmbedKey(key) {
		return value.FromString(""), nil
	}
	return value.FromSafeString((&deferred{Kind: deferredEmbed, Source: written(args[0]), Key: key}).marker()), nil
}

func optionalText(kwargs named, key string) *string {
	given, present := kwargs[key]
	if !present || absent(given) {
		return nil
	}
	text := written(given)
	return &text
}

func siteList(_ *minijinja.State, args []value.Value, kwargs named) (value.Value, error) {
	if err := errors.Join(needed(args, 2), unknownArguments(kwargs, "sort", "limit", "where", "exclude", "heading", "blocks")); err != nil {
		return value.Undefined(), err
	}
	wanted := deferred{
		Kind: deferredList, Owner: written(args[0]), Entity: written(args[1]), Limit: usualList, Conditions: object{},
		Sort: optionalText(kwargs, "sort"), Exclude: optionalText(kwargs, "exclude"), Heading: optionalText(kwargs, "heading"),
	}
	if given := kwargs["limit"]; !absent(given) {
		limit, valid := given.AsInt()
		if !valid || limit < 0 {
			return value.Undefined(), errors.New("invalid operation: cannot convert to unsigned integer")
		}
		wanted.Limit = min(max(int(limit), 1), longestList)
	}
	if items, isList := untemplated(kwargs["blocks"]).([]any); isList && len(items) > 0 {
		wanted.Blocks = items
	}
	if given := kwargs["where"]; !absent(given) {
		conditions, isMap := untemplated(given).(object)
		if !isMap {
			return value.Undefined(), errors.New("site_list: where is a map of field to value")
		}
		wanted.Conditions = conditions
	}
	return value.FromSafeString(wanted.marker()), nil
}

func themeAsset(state *minijinja.State, args []value.Value, _ named) (value.Value, error) {
	if err := needed(args, 1); err != nil {
		return value.Undefined(), err
	}
	theme, _ := state.Lookup("__site_theme").AsString()
	if theme == "" {
		return value.FromString(""), nil
	}
	return value.FromString(publicBase + "/themes/" + theme + "/" + strings.TrimLeft(written(args[0]), "/")), nil
}

func urlFor(state *minijinja.State, args []value.Value, kwargs named) (value.Value, error) {
	if err := needed(args, 1); err != nil {
		return value.Undefined(), err
	}
	page := written(args[0])
	declared, known := state.Lookup("__site_pages").GetAttr(pageOwner(state)).GetAttr(page).AsString()
	if !known {
		return value.Undefined(), fmt.Errorf("url_for: unknown page %s", page)
	}
	path, err := sitepack.ParsePath(declared)
	if err != nil {
		return value.Undefined(), err
	}
	values := map[string]string{}
	for _, name := range path.Parameters() {
		given, present := kwargs[name]
		if !present {
			return value.Undefined(), fmt.Errorf("missing argument: missing keyword argument '%s'", name)
		}
		values[name] = given.String()
	}
	if err := unknownArguments(kwargs, path.Parameters()...); err != nil {
		return value.Undefined(), err
	}
	built, complete := path.Build(values)
	if !complete {
		return value.Undefined(), fmt.Errorf("url_for: missing parameters for %s", page)
	}
	prefix, _ := state.Lookup("site").GetAttr("prefix").AsString()
	return value.FromString(prefix + built), nil
}
