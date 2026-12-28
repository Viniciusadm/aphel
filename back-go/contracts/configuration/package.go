package configuration

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/field"
	"aphel/fields/settings"
	"aphel/payload"
	"aphel/version"
)

const (
	Format        = "aphel-config"
	FormatVersion = 1

	CodeInvalidPackage = "invalid_package"

	longestName        = 140
	longestDescription = 2000
	longestAuthor      = 140
	largestPackage     = 2 * 1024 * 1024
	longestKey         = 64
)

var Locales = []string{"pt-BR", "en"}

type Package struct {
	_             payload.Strict
	Format        string         `json:"format"`
	FormatVersion uint32         `json:"format_version"`
	MinAphel      string         `json:"min_aphel_version"`
	ID            *string        `json:"id,omitempty"`
	Version       *string        `json:"version,omitempty"`
	Name          string         `json:"name"`
	Description   *string        `json:"description,omitempty"`
	Author        *string        `json:"author,omitempty"`
	Locale        string         `json:"locale"`
	Sections      map[string]any `json:"sections,default"`
}

type Metadata struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Author      *string `json:"author"`
	Locale      string  `json:"locale"`
}

func New(metadata Metadata) *Package {
	return &Package{
		Format: Format, FormatVersion: FormatVersion, MinAphel: version.Current, Name: metadata.Name,
		Description: metadata.Description, Author: metadata.Author, Locale: metadata.Locale, Sections: map[string]any{},
	}
}

func (p *Package) Metadata() *Metadata { return &Metadata{p.Name, p.Description, p.Author, p.Locale} }

func (p *Package) Section(key string) any { return p.Sections[key] }

type Issue struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (i Issue) Under(prefix string) Issue {
	i.Path = strings.TrimSuffix(prefix+"."+i.Path, ".")
	return i
}

func Under(prefix string, issues []Issue) []Issue {
	moved := make([]Issue, len(issues))
	for index, issue := range issues {
		moved[index] = issue.Under(prefix)
	}
	return moved
}

func Parse(content []byte) (*Package, []Issue) {
	var value any
	if err := payload.Decode(content, &value); err != nil {
		return nil, []Issue{{"", CodeInvalidPackage, "must be a JSON object"}}
	}
	return ParseValue(value)
}

func ParseValue(value any) (*Package, []Issue) {
	written, err := payload.Encode(value)
	if err != nil || len(written) > largestPackage {
		return nil, []Issue{{"", "package_too_large", fmt.Sprintf("a package can have at most %d bytes", largestPackage)}}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, []Issue{{"", CodeInvalidPackage, "must be a JSON object"}}
	}
	if object["format"] != Format {
		return nil, []Issue{{"format", "invalid_format", `must be "` + Format + `"`}}
	}
	parsed := &Package{}
	if err := payload.Convert(value, parsed); err != nil {
		return nil, []Issue{{"", CodeInvalidPackage, err.Error()}}
	}
	if parsed.Sections == nil {
		parsed.Sections = map[string]any{}
	}
	return parsed, nil
}

func (p *Package) HeaderIssues() []Issue {
	var issues []Issue
	add := func(refused bool, path, code, message string) {
		if refused {
			issues = append(issues, Issue{path, code, message})
		}
	}
	atMost := func(value *string, most int) bool { return value == nil || utf8.RuneCountInString(*value) <= most }
	add(p.FormatVersion == 0 || p.FormatVersion > FormatVersion, "format_version", "unsupported_format_version", fmt.Sprintf("this Aphel reads format versions up to %d", FormatVersion))
	required, known := parseRelease(p.MinAphel)
	current, _ := parseRelease(version.Current)
	add(!known, "min_aphel_version", "invalid_version", "must be a version such as 0.1.0")
	add(known && slices.Compare(required[:], current[:]) > 0, "min_aphel_version", "aphel_too_old",
		fmt.Sprintf("the package requires Aphel %s or newer (this is %s)", p.MinAphel, version.Current))
	name := strings.TrimSpace(p.Name)
	add(name == "" || !atMost(&name, longestName), "name", "invalid_name", fmt.Sprintf("must have between 1 and %d characters", longestName))
	add(!atMost(p.Description, longestDescription), "description", "invalid_description", fmt.Sprintf("must have at most %d characters", longestDescription))
	add(!atMost(p.Author, longestAuthor), "author", "invalid_author", fmt.Sprintf("must have at most %d characters", longestAuthor))
	add(!slices.Contains(Locales, p.Locale), "locale", "unsupported_locale", "must be one of "+strings.Join(Locales, ", "))
	return issues
}

func parseRelease(written string) (release [3]uint64, known bool) {
	parts := strings.Split(strings.TrimSpace(written), ".")
	if len(parts) != len(release) {
		return release, false
	}
	for index, part := range parts {
		number, err := strconv.ParseUint(strings.TrimPrefix(part, "+"), 10, 64)
		if err != nil {
			return release, false
		}
		release[index] = number
	}
	return release, true
}

func ParseSection[T any](content any) (T, *Issue) {
	var parsed T
	if err := payload.Convert(content, &parsed); err != nil {
		return parsed, &Issue{"", "invalid_section", err.Error()}
	}
	return parsed, nil
}

func ValidKey(key string) bool { return field.Identifier(key, longestKey) }

const (
	CodeInvalidKey    = "invalid_key"
	CodeDuplicatedKey = "duplicated_key"
	KeyShape          = "must be snake_case: lowercase letters, digits and single underscores, starting with a letter (max 64)"
)

func CheckKey(key, path string, seen map[string]bool) []Issue {
	if !ValidKey(key) {
		return []Issue{{path, CodeInvalidKey, KeyShape}}
	}
	if seen[key] {
		return []Issue{{path, CodeDuplicatedKey, "is declared more than once"}}
	}
	seen[key] = true
	return nil
}

func KeyFromName(name string) string {
	key, tidy := settings.OptionValue(name), strings.TrimSpace(name)
	if key == "" {
		return "item"
	}
	if tidy[0] >= '0' && tidy[0] <= '9' {
		return "item_" + strings.TrimPrefix(key, "option_")
	}
	return key
}

func FreeKey(name string, longest int, taken func(key string) bool) string {
	base := KeyFromName(name)
	base = strings.TrimRight(base[:min(len(base), longest)], "_")
	candidate := base
	for suffix := 2; taken(candidate); suffix++ {
		candidate = base + "_" + strconv.Itoa(suffix)
	}
	return candidate
}

type Named struct {
	ID   string
	Name string
}

type Keyed struct {
	ID       string
	Key      string
	Explicit bool
}

func AssignKeys(items []Named, stored map[string]string) []Keyed {
	taken := map[string]bool{}
	for _, item := range items {
		if key, known := stored[item.ID]; known {
			taken[key] = true
		}
	}
	keyed := make([]Keyed, len(items))
	for index, item := range items {
		if key, known := stored[item.ID]; known {
			keyed[index] = Keyed{item.ID, key, true}
			continue
		}
		base := KeyFromName(item.Name)
		key := base
		for suffix := 2; taken[key]; suffix++ {
			key = base + "_" + strconv.Itoa(suffix)
		}
		taken[key] = true
		keyed[index] = Keyed{item.ID, key, false}
	}
	return keyed
}
