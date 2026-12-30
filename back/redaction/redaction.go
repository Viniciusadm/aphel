package redaction

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/payload"
)

const (
	Mark = "[redacted]"

	shortestValue  = 3
	fewestDigits   = 6
	shortestInName = 2
)

type Redaction struct {
	values   map[string]bool
	fields   map[string]bool
	mentions map[string]bool
}

func New() *Redaction {
	return &Redaction{map[string]bool{}, map[string]bool{}, map[string]bool{}}
}

func (r *Redaction) Merge(other *Redaction) {
	maps.Copy(r.values, other.values)
	maps.Copy(r.fields, other.fields)
	maps.Copy(r.mentions, other.mentions)
}

func tidy(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	return value, utf8.RuneCountInString(value) >= shortestValue
}

func (r *Redaction) AddValue(value string) {
	if value, ok := tidy(value); ok {
		r.values[value] = true
	}
}

func textsIn(value any) []string {
	switch value := value.(type) {
	case string:
		return []string{value}
	case []any:
		var texts []string
		for _, item := range value {
			texts = append(texts, textsIn(item)...)
		}
		return texts
	case map[string]any:
		var texts []string
		for _, item := range value {
			texts = append(texts, textsIn(item)...)
		}
		return texts
	}
	return nil
}

func (r *Redaction) AddValues(content any) {
	for _, text := range textsIn(content) {
		r.AddValue(text)
	}
}

func (r *Redaction) AddField(name string) { r.fields[name] = true }

func phoneLike(value string) bool {
	return !strings.ContainsFunc(value, func(letter rune) bool {
		return (letter < '0' || letter > '9') && !strings.ContainsRune(" +()-./", letter)
	})
}

func identifier(value string) bool { return len(digitsOf(value)) >= fewestDigits && phoneLike(value) }

func emailLike(value string) bool {
	local, domain, found := strings.Cut(value, "@")
	return found && local != "" && strings.Contains(domain, ".") && !strings.ContainsFunc(value, unicode.IsSpace)
}

func (r *Redaction) AddMentions(content any) {
	for _, text := range textsIn(content) {
		text, long := tidy(text)
		if long {
			r.mentions[text] = true
		}
		if identifier(text) {
			r.mentions[digitsOf(text)] = true
		}
	}
}

func (r *Redaction) AddIdentifiers(content any) {
	for _, text := range textsIn(content) {
		if text = strings.TrimSpace(text); identifier(text) || emailLike(text) {
			r.AddMentions(text)
		}
	}
}

func (r *Redaction) AddFullName(name string) {
	words := strings.Fields(name)
	short := slices.ContainsFunc(words, func(word string) bool { return utf8.RuneCountInString(word) < shortestInName })
	if len(words) >= 2 && !short {
		r.mentions[strings.ToLower(strings.Join(words, " "))] = true
	}
}

func (r *Redaction) Empty() bool { return len(r.values) == 0 && len(r.fields) == 0 }

func (r *Redaction) Mentions() *Redaction {
	return &Redaction{maps.Clone(r.mentions), map[string]bool{}, map[string]bool{}}
}

func (r *Redaction) Values() []string { return slices.Sorted(maps.Keys(r.values)) }

func wordLetter(letter rune) bool { return unicode.IsLetter(letter) || unicode.IsNumber(letter) }

func findWhole(text, value string, from int) int {
	first, _ := utf8.DecodeRuneInString(value)
	last, _ := utf8.DecodeLastRuneInString(value)
	for {
		at := strings.Index(text[from:], value)
		if at < 0 {
			return -1
		}
		start := from + at
		end := start + len(value)
		before, sized := utf8.DecodeLastRuneInString(text[:start])
		after, more := utf8.DecodeRuneInString(text[end:])
		if !(wordLetter(first) && sized > 0 && wordLetter(before)) && !(wordLetter(last) && more > 0 && wordLetter(after)) {
			return start
		}
		from = end
	}
}

func decode(written string) (value any, ok bool) {
	reader := json.NewDecoder(bytes.NewReader([]byte(written)))
	reader.UseNumber()
	if reader.Decode(&value) != nil {
		return nil, false
	}
	_, err := reader.Token()
	return value, err == io.EOF
}

func (r *Redaction) ApplyText(written string) (string, bool) {
	if content, ok := decode(written); ok {
		redacted, changed := r.Apply(content)
		if !changed {
			return written, false
		}
		encoded, err := payload.Encode(redacted)
		return string(encoded), err == nil
	}
	changed := false
	for _, value := range r.Values() {
		for cursor := 0; ; {
			lowered := strings.ToLower(written)
			if len(lowered) != len(written) {
				return Mark, true
			}
			start := findWhole(lowered, value, cursor)
			if start < 0 {
				break
			}
			written = written[:start] + Mark + written[start+len(value):]
			cursor, changed = start+len(Mark), true
		}
	}
	return written, changed
}

func (r *Redaction) matches(text string) bool {
	if text == Mark {
		return false
	}
	lowered := strings.ToLower(text)
	for value := range r.values {
		if findWhole(lowered, value, 0) >= 0 {
			return true
		}
	}
	return false
}

func (r *Redaction) Apply(content any) (redacted any, changed bool) {
	switch content := content.(type) {
	case string:
		if r.matches(content) {
			return Mark, true
		}
	case []any:
		for index, item := range content {
			replaced, touched := r.Apply(item)
			content[index], changed = replaced, changed || touched
		}
	case map[string]any:
		field, _ := content["field"].(string)
		for key, item := range content {
			whole := r.fields[key] || r.fields[field] && (key == "old" || key == "new")
			replaced, touched := any(Mark), item != Mark
			if !whole || item == nil {
				replaced, touched = r.Apply(item)
			}
			content[key], changed = replaced, changed || touched
		}
	}
	return content, changed
}
