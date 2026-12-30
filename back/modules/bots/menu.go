package bots

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"aphel/contracts/messaging"
	"aphel/text"
)

const (
	longestListTitle = 24
	usualButton      = "Opções"
)

type outgoing struct {
	body    string
	content messaging.Content
}

func plain(body string) outgoing {
	return outgoing{body, messaging.Content{Type: messaging.TextContent}}
}

func (m *menu) numbered() outgoing {
	lines := make([]string, len(m.Options))
	for index := range m.Options {
		lines[index] = fmt.Sprintf("%d - %s", index+1, m.Options[index].Label)
	}
	return plain(m.Text + "\n\n" + strings.Join(lines, "\n"))
}

func (m *menu) choices(shown func(*option) messaging.ChoiceOption) []messaging.ChoiceOption {
	choices := make([]messaging.ChoiceOption, len(m.Options))
	for index := range m.Options {
		choices[index] = shown(&m.Options[index])
	}
	return choices
}

func (m *menu) fitsButtons(limits *messaging.Limits) bool {
	for index := range m.Options {
		if utf8.RuneCountInString(m.Options[index].Label) > limits.MaxButtonTitle {
			return false
		}
	}
	return len(m.Options) <= limits.MaxButtons
}

func (m *menu) message(limits *messaging.Limits) outgoing {
	switch {
	case limits == nil:
		return m.numbered()
	case m.fitsButtons(limits):
		return outgoing{m.Text, messaging.Content{Type: messaging.ButtonsContent, Options: m.choices(func(one *option) messaging.ChoiceOption {
			return messaging.ChoiceOption{ID: one.Key, Title: one.Label}
		})}}
	case len(m.Options) <= limits.MaxListOptions:
		button := usualButton
		if m.Button != nil && strings.TrimSpace(*m.Button) != "" {
			button = *m.Button
		}
		return outgoing{m.Text, messaging.Content{
			Type: messaging.ListContent, Button: text.Truncate(button, max(limits.MaxButtonTitle, 1)),
			Sections: []messaging.ChoiceSection{{Options: m.choices(func(one *option) messaging.ChoiceOption {
				return messaging.ChoiceOption{ID: one.Key, Title: text.Truncate(one.Label, longestListTitle), Description: one.Description}
			})}},
		}}
	}
	return m.numbered()
}

func (m *menu) choose(said, optionID string) *option {
	reply := text.NormalizeName(said)
	number, err := strconv.Atoi(strings.TrimRight(reply, ".)-"))
	numbered := err == nil && number >= 0
	for index := range m.Options {
		if optionID != "" && m.Options[index].Key == optionID {
			return &m.Options[index]
		}
	}
	if numbered {
		if number < 1 || number > len(m.Options) {
			return nil
		}
		return &m.Options[number-1]
	}
	for index := range m.Options {
		if one := &m.Options[index]; text.NormalizeName(one.Label) == reply || text.NormalizeName(one.Key) == reply {
			return one
		}
	}
	return nil
}

func (d *definition) asksPerson(said string) bool {
	padded := " " + text.NormalizeName(said) + " "
	for _, keyword := range d.Keywords {
		if wanted := cmp.Or(text.NormalizeName(keyword), padded+padded); strings.Contains(padded, " "+wanted+" ") {
			return true
		}
	}
	return false
}
