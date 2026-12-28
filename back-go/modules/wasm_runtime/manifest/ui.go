package manifest

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/payload"
)

const (
	DefaultUI          = "default"
	longestUILabel     = 60
	longestDescription = 300
	mostTokens         = 400
)

var previewed = []string{"primary", "background", "foreground", "accent"}

type UI struct {
	_           payload.Strict
	Label       string    `json:"label"`
	Description *string   `json:"description"`
	Tokens      TokenSets `json:"tokens,default"`
}

type TokenSets struct {
	_      payload.Strict
	Shared map[string]any `json:"shared,default"`
	Light  map[string]any `json:"light,default"`
	Dark   map[string]any `json:"dark,default"`
}

func (u *UI) check(problems *fault.Problems) {
	if length := utf8.RuneCountInString(strings.TrimSpace(u.Label)); length == 0 || length > longestUILabel {
		problems.Check("ui.label", fmt.Sprintf("must have 1 to %d characters", longestUILabel))
	}
	if u.Description != nil && utf8.RuneCountInString(*u.Description) > longestDescription {
		problems.Check("ui.description", fmt.Sprintf("must have at most %d characters", longestDescription))
	}
	if len(u.Tokens.Shared)+len(u.Tokens.Light)+len(u.Tokens.Dark) > mostTokens {
		problems.Check("ui.tokens", fmt.Sprintf("can set at most %d tokens", mostTokens))
		return
	}
	for _, set := range []struct {
		name   string
		values map[string]any
	}{{"shared", u.Tokens.Shared}, {"light", u.Tokens.Light}, {"dark", u.Tokens.Dark}} {
		for name, value := range sorted(set.values) {
			path := fmt.Sprintf("ui.tokens.%s.%s", set.name, name)
			known := tokens()[name]
			if known == nil {
				problems.Check(path, "is not a design token")
			} else if _, problem := known.render(value); problem != "" {
				problems.Check(path, problem)
			}
		}
	}
}

func (u *UI) CSS() string {
	return block("html:root", u.Tokens.Shared, false) +
		block("html:root:not([data-theme='dark'])", u.Tokens.Light, false) +
		block("html[data-theme='dark']", u.Tokens.Dark, true)
}

func block(selector string, values map[string]any, dark bool) string {
	var written strings.Builder
	for name, value := range sorted(values) {
		known := tokens()[name]
		if known == nil {
			continue
		}
		rendered, problem := known.render(value)
		if problem != "" {
			continue
		}
		property := known.OrganizationLight
		if dark {
			property = known.OrganizationDark
		}
		if property != nil {
			rendered = fmt.Sprintf("var(--%s, %s)", *property, rendered)
		}
		fmt.Fprintf(&written, "--%s:%s;", name, rendered)
	}
	if written.Len() == 0 {
		return ""
	}
	return selector + "{" + written.String() + "}\n"
}

func (u *UI) Preview() map[string]string {
	preview := map[string]string{}
	for _, name := range previewed {
		value, present := u.Tokens.Light[name]
		if !present {
			value = u.Tokens.Shared[name]
		}
		if text, ok := value.(string); ok {
			preview[name] = text
		}
	}
	return preview
}

func (u *UI) HasTokens() bool {
	return len(u.Tokens.Shared)+len(u.Tokens.Light)+len(u.Tokens.Dark) > 0
}
