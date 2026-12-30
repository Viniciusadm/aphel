package followers

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/change"
	"aphel/field"
	"aphel/fields"
	"aphel/text"
)

const (
	shownChanges = 3
	longestValue = 80
	emptyValue   = "—"
)

type described struct {
	Field string `json:"field"`
	Label string `json:"label"`
	Old   any    `json:"old"`
	New   any    `json:"new"`
}

func changesIn(payload json.RawMessage) []change.Field {
	var written struct {
		Changes []change.Field `json:"changes"`
	}
	if json.Unmarshal(payload, &written) != nil {
		return nil
	}
	return slices.DeleteFunc(written.Changes, func(one change.Field) bool { return one.Field == "" })
}

func describeChanges(ctx context.Context, kind, userID string, changes []change.Field) ([]described, string, error) {
	policy, err := policyOf(ctx, kind, userID)
	if err != nil {
		return nil, "", err
	}
	definitions, err := fields.Definitions(ctx, kind)
	if err != nil {
		return nil, "", err
	}
	known := map[string]*field.Definition{}
	for index := range definitions {
		known[definitions[index].Key] = &definitions[index]
	}
	var items []described
	var lines []string
	for _, one := range changes {
		if policy.Path(one.Field) == fields.Hidden {
			continue
		}
		key, _, _ := strings.Cut(strings.TrimPrefix(one.Field, fields.CustomPrefix+"."), ".")
		item, line := describe(one, known[key])
		items, lines = append(items, item), append(lines, line)
	}
	if hidden := len(lines) - shownChanges; hidden > 0 {
		lines = append(lines[:shownChanges], "+"+strconv.Itoa(hidden))
	}
	return items, strings.Join(lines, "\n"), nil
}

func describe(one change.Field, definition *field.Definition) (described, string) {
	item := described{one.Field, one.Field, one.Old, one.New}
	if definition != nil {
		item.Label = definition.Label
		if definition.Sensitive {
			hidden := change.Redacted(one.Field)
			item.Old, item.New = hidden.Old, hidden.New
			return item, item.Label
		}
	}
	return item, fmt.Sprintf("%s: %s → %s", item.Label, display(one.Old, definition), display(one.New, definition))
}

func display(value any, definition *field.Definition) string {
	switch written := value.(type) {
	case nil:
		return emptyValue
	case string:
		if written == "" {
			return emptyValue
		}
		if definition != nil {
			if option := definition.OptionWith(written); option != nil {
				written = option.Label
			}
		}
		return text.Truncate(written, longestValue)
	case []any:
		shown := make([]string, len(written))
		for index, item := range written {
			shown[index] = display(item, definition)
		}
		return text.Truncate(strings.Join(shown, ", "), longestValue)
	case map[string]any:
		for _, key := range []string{"name", "title", "display_name", "label"} {
			if name, ok := written[key].(string); ok {
				return text.Truncate(name, longestValue)
			}
		}
	}
	content, err := json.Marshal(value)
	if err != nil {
		return emptyValue
	}
	if _, object := value.(map[string]any); object {
		return text.Truncate(string(content), longestValue)
	}
	return string(content)
}
