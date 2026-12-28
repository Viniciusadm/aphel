package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"aphel/contracts/connectors"
	"aphel/module"
	"aphel/record"
	"aphel/records"
	"aphel/text"
)

const (
	longestPart = 120
	forbidden   = `<>:"/\|?*`
	ownerPrefix = "owner."
)

var modifiers = map[string]func(string) string{"digits": text.Digits, "upper": strings.ToUpper, "lower": strings.ToLower}

type filing struct {
	Root       string  `json:"root"`
	Accepted   *string `json:"accepted"`
	Unaccepted *string `json:"unaccepted"`
}

type piece struct {
	literal string
	key     string
	changes []func(string) string
}

func parse(template string) ([]piece, error) {
	var parts []piece
	for rest := template; ; {
		before, after, opened := strings.Cut(rest, "{")
		if !opened && strings.Contains(rest, "}") {
			return nil, errors.New("a } has no matching {")
		}
		if before != "" {
			parts = append(parts, piece{literal: before})
		}
		if !opened {
			return parts, nil
		}
		inside, left, closed := strings.Cut(after, "}")
		if !closed {
			return nil, errors.New("a { is not closed")
		}
		value, err := placeholder(inside)
		if err != nil {
			return nil, err
		}
		parts, rest = append(parts, value), left
	}
}

func placeholder(written string) (piece, error) {
	words := strings.Split(written, "|")
	value := piece{key: strings.TrimSpace(words[0])}
	name := strings.TrimPrefix(value.key, ownerPrefix)
	if name == "" || strings.ContainsFunc(name, func(letter rune) bool {
		return letter != '_' && (letter > unicode.MaxASCII || !unicode.IsLetter(letter) && !unicode.IsDigit(letter))
	}) {
		return value, fmt.Errorf("{%s} is not a valid placeholder", value.key)
	}
	for _, word := range words[1:] {
		change, known := modifiers[strings.TrimSpace(word)]
		if !known {
			return value, fmt.Errorf("|%s is not known; use |digits, |upper or |lower", strings.TrimSpace(word))
		}
		value.changes = append(value.changes, change)
	}
	return value, nil
}

func isSlash(letter rune) bool { return letter == '/' || letter == '\\' }

func segments(path string) []string { return strings.FieldsFunc(path, isSlash) }

func isAbsolute(path string) bool {
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\\`) {
		return true
	}
	return len(path) >= 3 && path[0] <= unicode.MaxASCII && unicode.IsLetter(rune(path[0])) && path[1] == ':' && isSlash(rune(path[2]))
}

func normalized(path string) string {
	lowered := strings.ToLower(strings.ReplaceAll(path, `\`, "/"))
	if trimmed := strings.TrimRight(lowered, "/"); trimmed != "" || lowered == "" {
		return trimmed
	}
	return "/"
}

func within(path, root string) bool {
	path, root = normalized(path), normalized(root)
	return path == root || strings.HasPrefix(path, strings.TrimRight(root, "/")+"/")
}

func climbs(path string) bool {
	return slices.ContainsFunc(segments(path), func(segment string) bool {
		segment = strings.TrimSpace(segment)
		return segment == "." || segment == ".."
	})
}

func templateProblem(template string) string {
	switch {
	case isAbsolute(template):
		return "write the path inside the destination folder, without the drive"
	case len(segments(template)) == 0:
		return "write the path of the file inside the destination folder"
	case climbs(template):
		return "cannot use . or .. in the path"
	}
	if _, err := parse(template); err != nil {
		return err.Error()
	}
	return ""
}

func rootProblem(root string) string {
	switch {
	case !isAbsolute(root):
		return `write the full path on the agent's computer, for example D:\Clientes`
	case climbs(root):
		return "cannot use . or .. in the path"
	}
	return ""
}

func (f *filing) loopsBack(watched string, subfolders bool) bool {
	if !within(f.Root, watched) {
		return false
	}
	return subfolders || normalized(f.Root) == normalized(watched) && slices.ContainsFunc([]*string{f.Accepted, f.Unaccepted}, func(template *string) bool {
		return template != nil && len(segments(*template)) < 2
	})
}

func clean(value string) string {
	replaced := strings.Map(func(letter rune) rune {
		if unicode.IsControl(letter) || strings.ContainsRune(forbidden, letter) {
			return '-'
		}
		return letter
	}, value)
	return strings.TrimSpace(text.Cut(strings.TrimRight(strings.TrimSpace(replaced), ". "), longestPart))
}

func extensionOf(name string) string {
	at := strings.LastIndex(name, ".")
	if at < 0 || strings.ContainsFunc(name[at:], isSlash) {
		return ""
	}
	return name[at+1:]
}

func textOf(value any) (string, bool) {
	switch written := value.(type) {
	case string:
		return written, true
	case json.Number:
		return written.String(), true
	case int, int64, float64, bool:
		return fmt.Sprint(written), true
	case map[string]any:
		for _, key := range []string{"label", "name", "value"} {
			if found, ok := textOf(written[key]); ok {
				return found, true
			}
		}
	}
	return "", false
}

func fieldOf(values record.Values, name string) string {
	custom, _ := values["custom_fields"].(map[string]any)
	for _, value := range []any{values[name], custom[name]} {
		if found, ok := textOf(value); ok {
			return found
		}
	}
	return ""
}

type destination struct {
	folder   *folder
	original string
	outcome  *connectors.Outcome
	values   map[string]string
	owner    func() record.Values
}

func (f *folder) destination(ctx context.Context, original string, outcome *connectors.Outcome, received time.Time) *destination {
	given := outcome.Filing
	if given == nil {
		given = &connectors.Filing{}
	}
	date := received
	if given.Date != nil {
		if parsed, err := time.Parse(time.DateOnly, text.Cut(*given.Date, len(time.DateOnly))); err == nil {
			date = parsed
		}
	}
	name := original
	if given.Name != nil && strings.TrimSpace(*given.Name) != "" {
		name = *given.Name
	}
	values := map[string]string{}
	for key, value := range given.Values {
		values[key] = value
	}
	values["name"], values["original"], values["extension"] = name, original, strings.ToLower(extensionOf(original))
	values["year"], values["month"], values["day"] = date.Format("2006"), date.Format("01"), date.Format("02")
	return &destination{folder: f, original: original, outcome: outcome, values: values, owner: ownerOf(ctx, given)}
}

func ownerOf(ctx context.Context, given *connectors.Filing) func() record.Values {
	var found record.Values
	searched := given.OwnerType == nil || given.OwnerID == nil
	return func() record.Values {
		if searched {
			return found
		}
		searched = true
		registry, err := module.Registry(ctx)
		if err != nil {
			return nil
		}
		if entity := registry.Find(*given.OwnerType); entity != nil {
			found, _ = records.Load(ctx, entity, *given.OwnerID)
		}
		return found
	}
}

func (d *destination) value(part piece) (string, error) {
	raw := d.values[part.key]
	if name, owned := strings.CutPrefix(part.key, ownerPrefix); owned {
		raw = fieldOf(d.owner(), name)
	}
	for _, change := range part.changes {
		raw = change(raw)
	}
	if raw = clean(raw); raw == "" {
		return "", fmt.Errorf("{%s} has no value for this file", part.key)
	}
	return raw, nil
}

func (d *destination) segment(template string) (string, error) {
	parts, err := parse(template)
	if err != nil {
		return "", err
	}
	var written strings.Builder
	for _, part := range parts {
		value := part.literal
		if part.key != "" {
			if value, err = d.value(part); err != nil {
				return "", err
			}
		}
		written.WriteString(value)
	}
	name := clean(written.String())
	if name == "" || name == "." || name == ".." {
		return "", errors.New("the destination has an empty folder or file name")
	}
	return name, nil
}

func (d *destination) resolve() (target string, err error) {
	filing := d.folder.filing()
	if filing == nil {
		return "", nil
	}
	template := filing.Unaccepted
	if d.outcome.Status == connectors.Accepted {
		template = filing.Accepted
	}
	if template == nil || strings.TrimSpace(*template) == "" {
		return "", nil
	}
	names := segments(*template)
	for index, segment := range names {
		if names[index], err = d.segment(segment); err != nil {
			return "", err
		}
	}
	extension := extensionOf(d.original)
	if last := len(names) - 1; last >= 0 && extension != "" && !strings.HasSuffix(strings.ToLower(names[last]), "."+strings.ToLower(extension)) {
		names[last] += "." + extension
	}
	separator := "/"
	if strings.Contains(filing.Root, `\`) {
		separator = `\`
	}
	target = strings.TrimRightFunc(filing.Root, isSlash) + separator + strings.Join(names, separator)
	switch {
	case !within(target, filing.Root):
		return "", errors.New("the destination is outside the destination folder")
	case d.folder.Subfolders && within(target, d.folder.Path):
		return "", errors.New("the destination is inside the watched folder")
	}
	return target, nil
}

func positionOf(index int, name string) string { return "folders." + strconv.Itoa(index) + "." + name }
