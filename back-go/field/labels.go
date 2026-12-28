package field

import (
	"maps"
	"slices"
	"strings"
)

const defaultLocale = "pt-BR"

type Labels map[string]string

func Label(text string) Labels { return Labels{"en": text} }

func Localized(english, portuguese string) Labels {
	return Labels{"en": english, defaultLocale: portuguese}
}

func (l Labels) In(locale string) string {
	language, _, _ := strings.Cut(locale, "-")
	for _, known := range []string{locale, language, "en"} {
		if text, ok := l[known]; ok {
			return text
		}
	}
	for _, known := range slices.Sorted(maps.Keys(l)) {
		return l[known]
	}
	return ""
}

func (l Labels) Text() string { return l.In(defaultLocale) }

func (l Labels) Holds(text string) bool { return slices.Contains(slices.Collect(maps.Values(l)), text) }

type Choice struct {
	Value  string
	Labels Labels
	Color  string
}

type Spec struct {
	Module  string
	Key     string
	Labels  Labels
	Type    Type
	Config  Config
	Options []Choice
}
