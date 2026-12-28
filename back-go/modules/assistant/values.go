package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/field"
	"aphel/fields"
	"aphel/text"
)

var (
	trueWords  = []string{"sim", "s", "yes", "y", "true", "verdadeiro", "marcado", "x"}
	falseWords = []string{"nao", "n", "no", "false", "falso", "desmarcado"}
	dayLayouts = []string{"2006-1-2", "2/1/2006", "2-1-2006", "2.1.2006"}
)

type knownField struct {
	*fields.Resolved
	editable bool
}

type knownFields struct {
	shown     []knownField
	sensitive []string
}

type members []member

func fieldsKnown(set *fields.Set) *knownFields {
	known := &knownFields{}
	for index := range set.Fields {
		resolved := &set.Fields[index]
		if !resolved.Usable() {
			continue
		}
		if resolved.Sensitive || resolved.System != nil && resolved.System.Sensitive {
			known.sensitive = append(known.sensitive, resolved.Key)
			continue
		}
		system := resolved.System
		writable := system == nil || !system.ReadOnly && system.Computed == "" && !system.OwnerManaged
		known.shown = append(known.shown, knownField{resolved, resolved.Access == fields.Editable && writable})
	}
	return known
}

func (k *knownFields) find(key string) *knownField {
	position := slices.IndexFunc(k.shown, func(known knownField) bool { return known.Key == key })
	if position < 0 {
		wanted := text.NormalizeName(key)
		position = slices.IndexFunc(k.shown, func(known knownField) bool { return text.NormalizeName(known.Label) == wanted })
	}
	if position < 0 {
		return nil
	}
	return &k.shown[position]
}

func (f *knownField) options() []field.Option {
	return slices.DeleteFunc(slices.Clone(f.Options), func(option field.Option) bool { return !option.Active })
}

func (f *knownField) described() map[string]any {
	about := map[string]any{"key": f.Key, "label": f.Label, "type": f.Type, "editable": f.editable}
	if options := f.options(); len(options) > 0 {
		offered := make([]map[string]any, len(options))
		for index, option := range options {
			offered[index] = map[string]any{"value": option.Value, "label": option.Label}
		}
		about["options"] = offered
	}
	if f.Required {
		about["required"] = true
	}
	return about
}

func (f *knownField) of(values map[string]any) any {
	if f.Custom() {
		return mapIn(values[fields.CustomPrefix])[f.Key]
	}
	return values[f.Key]
}

func (m members) named(id string) (string, bool) {
	if position := slices.IndexFunc(m, func(known member) bool { return known.id == id }); position >= 0 {
		return m[position].name, true
	}
	return "", false
}

func (m members) resolve(written string) (string, error) {
	if _, valid := clock.ParseID(written); valid {
		if _, known := m.named(written); known {
			return written, nil
		}
	}
	if strings.Contains(written, "@") {
		if position := slices.IndexFunc(m, func(known member) bool { return strings.EqualFold(known.email, written) }); position >= 0 {
			return m[position].id, nil
		}
		return "", fmt.Errorf("no active member has the email %s", written)
	}
	wanted := text.NormalizeName(written)
	var found members
	var names []string
	for _, known := range m {
		name := text.NormalizeName(known.name)
		if first, _, _ := strings.Cut(name, " "); name == wanted || first == wanted {
			found, names = append(found, known), append(names, known.name)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no active member is called %s", written)
	case 1:
		return found[0].id, nil
	}
	return "", fmt.Errorf("more than one member matches %s: %s", written, strings.Join(names, ", "))
}

func (f *knownField) labelOf(value any) any {
	for _, option := range f.options() {
		if value == option.Value {
			return option.Label
		}
	}
	return value
}

func (f *knownField) display(value any, people members) any {
	switch f.Type {
	case field.Select:
		return f.labelOf(value)
	case field.MultiSelect:
		if items, many := value.([]any); many {
			labels := make([]any, len(items))
			for index, item := range items {
				labels[index] = f.labelOf(item)
			}
			return labels
		}
	case field.User:
		if id, written := value.(string); written {
			if name, known := people.named(id); known {
				return name
			}
		}
	}
	return value
}

func (f *knownField) shownIn(phrases *phrases, value any, people members) string {
	switch shown := f.display(value, people).(type) {
	case nil:
		return phrases.empty
	case bool:
		if shown {
			return phrases.yes
		}
		return phrases.no
	case string:
		if shown == "" {
			return phrases.empty
		}
		return shown
	case []any:
		parts := make([]string, len(shown))
		for index, item := range shown {
			if written, plain := item.(string); plain {
				parts[index] = written
			} else {
				parts[index] = ai.Written(item)
			}
		}
		return strings.Join(parts, ", ")
	default:
		return ai.Written(shown)
	}
}

func (k *knownFields) readable(values map[string]any, people members, only []string) map[string]any {
	shown := map[string]any{}
	for index := range k.shown {
		known := &k.shown[index]
		if only != nil && !slices.Contains(only, known.Key) {
			continue
		}
		if value := known.of(values); value != nil && value != "" {
			shown[known.Label] = known.display(value, people)
		}
	}
	return shown
}

func plainText(value any) (string, error) {
	switch value := value.(type) {
	case string:
		return strings.TrimSpace(value), nil
	case bool, int64, uint64, float64, json.Number:
		return ai.Written(value), nil
	}
	return "", errors.New("must be text")
}

func truth(value any) (bool, error) {
	switch value := value.(type) {
	case bool:
		return value, nil
	case string:
		word := text.NormalizeName(value)
		if slices.Contains(trueWords, word) {
			return true, nil
		}
		if slices.Contains(falseWords, word) {
			return false, nil
		}
	}
	return false, errors.New("must be yes or no")
}

func numeral(value any) (string, error) {
	written, err := plainText(value)
	if err != nil {
		return "", err
	}
	if _, typed := value.(string); !typed && value != true && value != false {
		return written, nil
	}
	cleaned := strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' || letter == '.' || letter == ',' || letter == '-' {
			return letter
		}
		return -1
	}, written)
	dot, comma := strings.LastIndexByte(cleaned, '.'), strings.LastIndexByte(cleaned, ',')
	switch {
	case dot >= 0 && comma > dot:
		cleaned = strings.ReplaceAll(strings.ReplaceAll(cleaned, ".", ""), ",", ".")
	case dot >= 0:
		cleaned = strings.ReplaceAll(cleaned, ",", "")
	default:
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
	}
	if _, err := strconv.ParseFloat(cleaned, 64); err != nil {
		return "", errors.New("must be a number")
	}
	return cleaned, nil
}

func day(value any) (string, error) {
	written, err := plainText(value)
	if err != nil {
		return "", err
	}
	if end := strings.IndexAny(written, "T "); end >= 0 {
		written = written[:end]
	}
	for _, layout := range dayLayouts {
		if known, err := time.Parse(layout, written); err == nil {
			return known.Format(time.DateOnly), nil
		}
	}
	return "", errors.New("must be a date such as 31/12/2026")
}

func (f *knownField) option(value any) (string, error) {
	written, err := plainText(value)
	if err != nil {
		return "", err
	}
	wanted, options := text.NormalizeName(written), f.options()
	labels := make([]string, len(options))
	for index, option := range options {
		if option.Value == written || text.NormalizeName(option.Label) == wanted {
			return option.Value, nil
		}
		labels[index] = option.Label
	}
	return "", fmt.Errorf("must be one of: %s", strings.Join(labels, ", "))
}

func (f *knownField) optionsIn(value any) (any, error) {
	items, many := value.([]any)
	if !many {
		written, err := plainText(value)
		if err != nil {
			return nil, err
		}
		for _, part := range strings.FieldsFunc(written, func(letter rune) bool { return letter == ';' || letter == ',' }) {
			if part = strings.TrimSpace(part); part != "" {
				items = append(items, part)
			}
		}
	}
	chosen := make([]any, len(items))
	for index, item := range items {
		option, err := f.option(item)
		if err != nil {
			return nil, err
		}
		chosen[index] = option
	}
	return chosen, nil
}

func (f *knownField) understood(value any, people members) (any, error) {
	switch f.Type {
	case field.Checkbox:
		return truth(value)
	case field.Number, field.Currency:
		return numeral(value)
	case field.Date:
		return day(value)
	case field.Select:
		return f.option(value)
	case field.MultiSelect:
		return f.optionsIn(value)
	case field.User:
		written, err := plainText(value)
		if err != nil {
			return nil, err
		}
		return people.resolve(written)
	case field.Text, field.LongText, field.Document, field.Email, field.URL, field.Phone:
		return plainText(value)
	}
	return nil, errors.New("this kind of field can only be changed in Aphel")
}

func (f *knownField) coerce(value any, people members) (any, error) {
	written, typed := value.(string)
	if value == nil || typed && strings.TrimSpace(written) == "" {
		if f.Type == field.Checkbox {
			return false, nil
		}
		if f.Required {
			return nil, errors.New("is required")
		}
		return nil, nil
	}
	understood, err := f.understood(value, people)
	if err != nil {
		return nil, err
	}
	_, err = f.Parse(understood)
	return understood, err
}
