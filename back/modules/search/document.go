package search

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"aphel/field"
	"aphel/fields"
	"aphel/text"
)

const (
	titleWeight   = 3
	systemWeight  = 2
	customWeight  = 1
	longestTitle  = 255
	contentPrefix = "@"
)

type indexed struct {
	key      string
	id       string
	column   string
	kind     field.Type
	position int
	title    bool
	code     bool
}

type entry struct {
	field    string
	position int
	weight   int
	title    bool
	value    string
	content  string
}

type display struct {
	Title         string
	TitleField    *string
	Subtitle      *string
	SubtitleField *string
}

type document struct {
	id      string
	owner   *string
	shown   display
	entries []entry
}

func isCode(known *fields.Resolved) bool {
	return known.Config.TitleCode && known.Definition.Active && !known.Definition.Sensitive && known.Type.Among(field.Text, field.Number)
}

func isIndexed(known *fields.Resolved) bool {
	if isCode(known) {
		return true
	}
	chosen := known.Definition.Searchable
	if known.System != nil {
		chosen = known.System.Searchable && !known.System.Sensitive
	}
	return chosen && known.Definition.Active && !known.Definition.Sensitive && known.Type.Textual()
}

func indexedFields(set *fields.Set) []indexed {
	var found []indexed
	for position := range set.Entity.Fields {
		system := &set.Entity.Fields[position]
		known := set.Find(system.Key)
		if known == nil || known.System == nil || !isIndexed(known) {
			continue
		}
		found = append(found, indexed{
			key: system.Key, column: system.Expression("r"), kind: system.Type, position: position,
			title: system.Type == field.Text && !isCode(known), code: isCode(known),
		})
	}
	for index := range set.Fields {
		known := &set.Fields[index]
		if known.System == nil && isIndexed(known) {
			found = append(found, indexed{
				key: known.Key, id: known.ID, kind: known.Type,
				position: len(set.Entity.Fields) + max(known.Position, 0), code: isCode(known),
			})
		}
	}
	return found
}

func codeKey(known []indexed) string {
	for _, one := range known {
		if one.code {
			return one.key
		}
	}
	return ""
}

func (i indexed) entry(written string) (entry, bool) {
	value := text.Cut(strings.TrimSpace(written), longestValue)
	content := searchable(value)
	if i.kind == field.Phone {
		content = cmp.Or(digitsOf(value), content)
	}
	weight := customWeight
	switch {
	case i.title || i.code:
		weight = titleWeight
	case i.id == "":
		weight = systemWeight
	}
	return entry{i.key, i.position, weight, i.title, value, content}, content != ""
}

type written struct{ key, text string }

func contentEntries(contents []written) []entry {
	var entries []entry
	for index, content := range contents {
		if folded := searchable(content.text); folded != "" {
			entries = append(entries, entry{
				field: contentPrefix + content.key, position: math.MaxInt32 - len(contents) + index, weight: customWeight,
				value: text.Cut(strings.TrimSpace(content.text), longestValue), content: folded,
			})
		}
	}
	return entries
}

func describe(row *sourceRow, known []indexed, contents []written) document {
	var entries []entry
	for _, one := range known {
		if made, ok := one.entry(row.values[one.key]); ok {
			entries = append(entries, made)
		}
	}
	entries = append(entries, contentEntries(contents)...)
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(a.position, b.position) })
	return document{row.id, row.owner, compose(entries, codeKey(known)), entries}
}

func compose(entries []entry, code string) display {
	var title, subtitle, prefix *entry
	for index := range entries {
		one := &entries[index]
		switch {
		case code != "" && one.field == code:
			prefix = one
		case strings.HasPrefix(one.field, contentPrefix):
		case title == nil || one.title && !title.title:
			title = one
		}
	}
	if title == nil {
		return display{}
	}
	folded := strings.ToLower(title.value)
	for index := range entries {
		one := &entries[index]
		if one == title || one == prefix || strings.HasPrefix(one.field, contentPrefix) || strings.Contains(folded, strings.ToLower(one.value)) {
			continue
		}
		subtitle = one
		break
	}
	shown := display{Title: title.value, TitleField: &title.field}
	if prefix != nil {
		shown.Title = prefix.value + " · " + title.value
	}
	shown.Title = text.Cut(shown.Title, longestTitle)
	if subtitle != nil {
		short := text.Cut(subtitle.value, longestTitle)
		shown.Subtitle, shown.SubtitleField = &short, &subtitle.field
	}
	return shown
}
