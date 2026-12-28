package styles

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"maps"
	"slices"

	"aphel/modules/site/blocks"
)

type (
	Object = blocks.Object

	Variation struct {
		Key    string `json:"key"`
		Styles Object `json:"styles"`
	}
)

var (
	//go:embed default.json
	defaultDocument []byte

	//go:embed variations.json
	variationDocument []byte

	Variations = decoded[[]Variation](variationDocument)

	requiredColors = []string{"base", "surface", "contrast", "muted", "border", "accent", "link", "on-accent"}
)

func decoded[T any](document []byte) (value T) {
	reader := json.NewDecoder(bytes.NewReader(document))
	reader.UseNumber()
	if err := reader.Decode(&value); err != nil {
		panic(err)
	}
	return value
}

func Default() Object { return decoded[Object](defaultDocument) }

func VariationOf(key string) (Object, bool) {
	index := slices.IndexFunc(Variations, func(known Variation) bool { return known.Key == key })
	if index < 0 {
		return nil, false
	}
	return Variations[index].Styles, true
}

func copied(value any) any {
	switch value := value.(type) {
	case Object:
		clone := maps.Clone(value)
		for key, item := range clone {
			clone[key] = copied(item)
		}
		return clone
	case []any:
		clone := make([]any, len(value))
		for index, item := range value {
			clone[index] = copied(item)
		}
		return clone
	}
	return value
}

func slugOf(entry any) (string, bool) {
	object, _ := entry.(Object)
	slug, named := object["slug"].(string)
	return slug, named
}

func named(list []any) bool {
	return !slices.ContainsFunc(list, func(entry any) bool {
		_, known := slugOf(entry)
		return !known
	})
}

func merged(base, over any) any {
	switch over := over.(type) {
	case nil:
		return base
	case Object:
		if below, matches := base.(Object); matches {
			for key, value := range over {
				if existing, present := below[key]; present {
					below[key] = merged(existing, value)
				} else {
					below[key] = copied(value)
				}
			}
			return below
		}
	case []any:
		if below, matches := base.([]any); matches && named(over) && named(below) {
			for _, entry := range over {
				slug, _ := slugOf(entry)
				index := slices.IndexFunc(below, func(existing any) bool {
					known, _ := slugOf(existing)
					return known == slug
				})
				if index < 0 {
					below = append(below, copied(entry))
				} else {
					below[index] = merged(below[index], entry)
				}
			}
			return below
		}
	}
	return copied(over)
}

func Resolve(layers ...any) Object {
	var resolved any = Default()
	for _, layer := range layers {
		if object, typed := layer.(Object); typed && object == nil {
			continue
		}
		resolved = merged(resolved, layer)
	}
	styles, valid := resolved.(Object)
	if !valid {
		styles = Object{}
	}
	palette, _ := styles["palette"].([]any)
	complete := !slices.ContainsFunc(requiredColors, func(color string) bool {
		return !slices.ContainsFunc(palette, func(entry any) bool {
			slug, _ := slugOf(entry)
			return slug == color
		})
	})
	if !complete {
		styles["palette"] = merged(styles["palette"], Default()["palette"])
	}
	return styles
}
