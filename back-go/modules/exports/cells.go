package exports

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/payload"
	"aphel/record"
	"aphel/sheet"
)

const (
	idColumn    = "id"
	mostColumns = 200
	cellTime    = "2006-01-02 15:04"
	storedTime  = "2006-01-02 15:04:05.999999999"
)

type column struct {
	key   string
	label string
	field *field.Definition
}

func columnOf(known *fields.Resolved) column { return column{known.Key, known.Label, known.Definition} }

func columnsOf(set *fields.Set, requested []string) ([]column, error) {
	var found []column
	if len(requested) == 0 {
		for index := range set.Fields {
			if known := &set.Fields[index]; known.Usable() {
				found = append(found, columnOf(known))
			}
		}
		return found, nil
	}
	var problems fault.Problems
	if len(requested) > mostColumns {
		problems.Check("columns", fmt.Sprintf("must have at most %d columns", mostColumns))
	}
	seen := map[string]bool{}
	for index, key := range requested {
		if key = strings.TrimSpace(key); seen[key] {
			continue
		}
		seen[key] = true
		path := fmt.Sprintf("columns.%d", index)
		switch known := set.Active(key); {
		case key == idColumn:
			found = append(found, column{key: idColumn, label: "ID"})
		case known != nil:
			found = append(found, columnOf(known))
		case set.Hides(key):
			problems.Check(path, fields.NotAccessible)
		default:
			problems.Check(path, "is not an active field")
		}
	}
	return found, fields.QueryFailure("invalid export columns", problems)
}

func texts(value any) []string {
	switch value := value.(type) {
	case string:
		return []string{value}
	case []string:
		return value
	case []any:
		var found []string
		for _, item := range value {
			if written, isText := item.(string); isText {
				found = append(found, written)
			}
		}
		return found
	}
	return nil
}

func written(value any) string {
	if text, isText := value.(string); isText {
		return text
	}
	content, err := payload.Encode(value)
	if err != nil {
		return ""
	}
	return string(content)
}

func numberCell(value any) sheet.Cell {
	text := written(value)
	if number, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil {
		return number
	}
	return text
}

func checkedCell(value any) sheet.Cell {
	if text := written(value); text == "1" || text == "true" {
		return "Sim"
	}
	return "Não"
}

func momentCell(value any, zone *time.Location) sheet.Cell {
	text := written(value)
	for _, format := range []string{time.RFC3339Nano, storedTime} {
		if moment, err := time.Parse(format, text); err == nil {
			return moment.In(zone).Format(cellTime)
		}
	}
	return text
}

func optionLabel(known *field.Definition, value string) string {
	if option := known.OptionWith(value); option != nil {
		return option.Label
	}
	return value
}

func (c *column) cell(id string, values record.Values, labels *labels, zone *time.Location) sheet.Cell {
	if c.field == nil {
		return id
	}
	value := values[c.key]
	if value == nil || value == "" {
		return nil
	}
	switch c.field.Type {
	case field.Number, field.Currency:
		return numberCell(value)
	case field.Checkbox:
		return checkedCell(value)
	case field.DateTime:
		return momentCell(value, zone)
	case field.Select:
		return optionLabel(c.field, written(value))
	case field.References:
		return strings.Join(texts(value), "; ")
	case field.MultiSelect:
		chosen := texts(value)
		named := make([]string, len(chosen))
		for index, option := range chosen {
			named[index] = optionLabel(c.field, option)
		}
		return strings.Join(named, "; ")
	case field.User:
		return labels.of(userLabels, written(value))
	case field.Team:
		return labels.of(teamLabels, written(value))
	case field.Record:
		if target := c.field.Config.Target; target != "" {
			return labels.of(target, written(value))
		}
	}
	return written(value)
}

const (
	userLabels = "\x00users"
	teamLabels = "\x00teams"
)

type labels struct{ known map[string]map[string]string }

func (l *labels) of(kind, id string) string {
	if label, known := l.known[kind][id]; known {
		return label
	}
	return id
}

func referencesOf(columns []column, rows map[string]record.Values) map[string][]string {
	found, seen := map[string][]string{}, map[[2]string]bool{}
	for _, chosen := range columns {
		if chosen.field == nil {
			continue
		}
		kind := map[field.Type]string{field.User: userLabels, field.Team: teamLabels, field.Record: chosen.field.Config.Target}[chosen.field.Type]
		if kind == "" {
			continue
		}
		for _, values := range rows {
			for _, id := range texts(values[chosen.key]) {
				if _, valid := clock.ParseID(id); !valid && chosen.field.Type == field.Record || seen[[2]string{kind, id}] {
					continue
				}
				seen[[2]string{kind, id}] = true
				found[kind] = append(found[kind], id)
			}
		}
	}
	return found
}
