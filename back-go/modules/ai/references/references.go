package references

import (
	"context"

	"aphel/clock"
	"aphel/contracts/configuration"
	"aphel/record"
)

type Fields map[string]string

func FieldsOf(ctx context.Context, registry *record.Registry, kind string) (Fields, error) {
	entity := registry.Find(kind)
	if entity == nil {
		return nil, nil
	}
	found := Fields{}
	for index := range entity.Fields {
		known := &entity.Fields[index]
		if known.Config.Target == "" {
			continue
		}
		portable, err := configuration.HasReferences(ctx, known.Config.Target)
		if err != nil {
			return nil, err
		}
		if portable {
			found[known.Key] = known.Config.Target
		}
	}
	return found, nil
}

func IsID(text string) bool {
	_, valid := clock.ParseID(text)
	return valid
}

type Translate func(kind, text string) string

func Rewrite(content any, fields Fields, translate Translate) any {
	switch content := content.(type) {
	case []any:
		rewritten := make([]any, len(content))
		for index := range content {
			rewritten[index] = Rewrite(content[index], fields, translate)
		}
		return rewritten
	case map[string]any:
		field, _ := content["field"].(string)
		kind := fields[field]
		rewritten := make(map[string]any, len(content))
		for key, child := range content {
			switch {
			case key != "value":
				rewritten[key] = Rewrite(child, fields, translate)
			case kind != "":
				rewritten[key] = translated(child, kind, translate)
			default:
				rewritten[key] = child
			}
		}
		return rewritten
	}
	return content
}

func translated(value any, kind string, translate Translate) any {
	switch value := value.(type) {
	case string:
		if found := translate(kind, value); found != "" {
			return found
		}
	case []any:
		all := make([]any, len(value))
		for index := range value {
			all[index] = translated(value[index], kind, translate)
		}
		return all
	}
	return value
}
