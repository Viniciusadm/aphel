package manifest

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
)

const (
	longestToken = 300
	mostFamilies = 6
	fontShape    = "must be an object with `families` and `fallback`"
	shadowShape  = "must be a list of shadows: [inset] x y [blur [spread]] color"
)

//go:embed tokens.json
var tokenContract []byte

type token struct {
	Name              string  `json:"name"`
	Kind              string  `json:"kind"`
	OrganizationLight *string `json:"org_light"`
	OrganizationDark  *string `json:"org_dark"`
}

var tokens = sync.OnceValue(func() map[string]*token {
	var contract struct {
		Tokens []*token `json:"tokens"`
	}
	if err := json.Unmarshal(tokenContract, &contract); err != nil {
		panic(err)
	}
	known := make(map[string]*token, len(contract.Tokens))
	for _, declared := range contract.Tokens {
		known[declared.Name] = declared
	}
	return known
})

var (
	forbidden = []string{";", "{", "}", "\\", "\"", "'", "<", ">", "@", "/*", "url(", "expression"}
	fallbacks = []string{"sans-serif", "serif", "monospace", "system-ui", "ui-sans-serif", "ui-serif", "ui-monospace"}
	families  = []string{
		"Inter", "Arial", "Helvetica", "Georgia", "Times New Roman", "Courier New", "Verdana", "Tahoma", "Trebuchet MS", "Segoe UI", "Roboto",
		"Menlo", "Consolas", "Monaco", "SF Pro Text", "Helvetica Neue", "Noto Sans",
	}

	hexColor      = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	functionColor = regexp.MustCompile(`^(?:rgb|rgba|hsl|hsla|oklch|oklab)\(\s*[0-9A-Za-z.%+\-/,\s]{1,80}\)$`)
	variable      = regexp.MustCompile(`^var\(--([a-z0-9-]+)\)$`)
	length        = regexp.MustCompile(`^-?(?:0|\d+(?:\.\d+)?(?:px|rem|em|%))$`)
	shadowLength  = regexp.MustCompile(`^-?(?:0|\d+(?:\.\d+)?(?:px|rem))$`)
	radius        = regexp.MustCompile(`^calc\(var\(--radius\)\s*[+-]\s*\d+(?:\.\d+)?(?:px|rem|em)\)$`)
	duration      = regexp.MustCompile(`^\d+(?:\.\d+)?(?:ms|s)$`)
	familyName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _-]{0,63}$`)
)

func (t *token) render(value any) (rendered, problem string) {
	text, textual := value.(string)
	if !textual {
		if t.Kind == "font" {
			return renderFont(value)
		}
		return "", "must be a string"
	}
	text = strings.TrimSpace(text)
	if problem := textProblem(text); problem != "" {
		return "", problem
	}
	if reference := variable.FindStringSubmatch(text); reference != nil {
		return text, t.referenceProblem(reference[1])
	}
	switch t.Kind {
	case "font":
		return "", fontShape
	case "color":
		return text, colorProblem(text)
	case "length":
		return text, matching(length.MatchString(text) || radius.MatchString(text), "must be a length such as 4px, 0.5rem or calc(var(--radius) - 2px)")
	case "duration":
		return text, matching(duration.MatchString(text), "must be a duration such as 150ms or 0.2s")
	}
	return text, shadowProblem(text)
}

func matching(matched bool, problem string) string {
	if matched {
		return ""
	}
	return problem
}

func textProblem(text string) string {
	lowered := strings.ToLower(text)
	switch {
	case text == "":
		return "must not be empty"
	case len(text) > longestToken:
		return fmt.Sprintf("must have at most %d characters", longestToken)
	case slices.ContainsFunc(forbidden, func(fragment string) bool { return strings.Contains(lowered, fragment) }):
		return "contains a character or function that is not allowed"
	}
	return ""
}

func (t *token) referenceProblem(name string) string {
	switch target := tokens()[name]; {
	case target == nil:
		return fmt.Sprintf("--%s is not a design token", name)
	case target.Kind != t.Kind:
		return fmt.Sprintf("--%s is not a token of the same kind", name)
	}
	return ""
}

func colorProblem(text string) string {
	return matching(hexColor.MatchString(text) || functionColor.MatchString(text) || text == "transparent" || text == "currentColor",
		"must be a hex, rgb(), hsl(), oklch() or oklab() color")
}

func shadowProblem(text string) string {
	if text == "none" {
		return ""
	}
	for _, layer := range outsideParentheses(text, func(letter rune) bool { return letter == ',' }) {
		parts := slices.DeleteFunc(outsideParentheses(strings.TrimSpace(layer), unicode.IsSpace), func(part string) bool { return part == "" })
		if len(parts) > 0 && parts[0] == "inset" {
			parts = parts[1:]
		}
		if len(parts) < 3 || len(parts) > 5 || colorProblem(parts[len(parts)-1]) != "" ||
			slices.ContainsFunc(parts[:len(parts)-1], func(part string) bool { return !shadowLength.MatchString(part) }) {
			return shadowShape
		}
	}
	return ""
}

func outsideParentheses(text string, separates func(rune) bool) []string {
	var parts []string
	start, depth := 0, 0
	for index, letter := range text {
		switch letter {
		case '(':
			depth++
		case ')':
			depth = max(depth-1, 0)
		}
		if depth == 0 && separates(letter) {
			parts = append(parts, text[start:index])
			start = index + len(string(letter))
		}
	}
	return append(parts, text[start:])
}

func renderFont(value any) (rendered, problem string) {
	described, ok := value.(map[string]any)
	if !ok {
		return "", fontShape
	}
	named, _ := described["families"].([]any)
	if len(named) == 0 || len(named) > mostFamilies {
		return "", fmt.Sprintf("`families` must list 1 to %d font names", mostFamilies)
	}
	fallback, _ := described["fallback"].(string)
	if !slices.Contains(fallbacks, fallback) {
		return "", "`fallback` must be one of " + strings.Join(fallbacks, ", ")
	}
	parts := make([]string, 0, len(named)+1)
	for _, family := range named {
		name, _ := family.(string)
		if !familyName.MatchString(name) {
			return "", "font names use letters, digits, spaces, `_` and `-`"
		}
		if !slices.Contains(families, name) {
			return "", fmt.Sprintf("font %s is neither bundled in `fonts` nor a known system font", name)
		}
		parts = append(parts, "'"+name+"'")
	}
	return strings.Join(append(parts, fallback), ", "), ""
}
