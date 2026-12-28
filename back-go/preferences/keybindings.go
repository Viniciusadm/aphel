package preferences

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"aphel/fault"
)

const (
	mostActions      = 500
	mostChords       = 4
	mostSteps        = 2
	lastFunction     = 24
	keybindingsField = "keybindings"
)

type Keybindings map[string][]string

var (
	actionShape = regexp.MustCompile(`^[a-z0-9][a-z0-9_.:/-]{0,95}$`)
	modifiers   = []string{"mod", "ctrl", "alt", "shift", "meta"}
	namedKeys   = []string{
		"enter", "escape", "space", "tab", "backspace", "delete", "insert", "home", "end",
		"pageup", "pagedown", "arrowup", "arrowdown", "arrowleft", "arrowright", "plus",
	}
)

func (k Keybindings) tidy(problems *fault.Problems) Keybindings {
	if len(k) > mostActions {
		problems.Check(keybindingsField, fmt.Sprintf("must have at most %d actions", mostActions))
		return Keybindings{}
	}
	actions := make([]string, 0, len(k))
	for action := range k {
		actions = append(actions, action)
	}
	slices.Sort(actions)
	tidied := make(Keybindings, len(k))
	for _, action := range actions {
		path := keybindingsField + "." + action
		switch chords := k[action]; {
		case !actionShape.MatchString(action):
			problems.Check(path, "is not a valid action id")
		case len(chords) > mostChords:
			problems.Check(path, fmt.Sprintf("must have at most %d key combinations", mostChords))
		default:
			tidied[action] = tidyChords(path, chords, problems)
		}
	}
	return tidied
}

func tidyChords(path string, chords []string, problems *fault.Problems) []string {
	kept := []string{}
	for _, chord := range chords {
		tidied, valid := tidyChord(chord)
		if !valid {
			problems.Check(path, `"`+chord+`" is not a valid key combination`)
		} else if !slices.Contains(kept, tidied) {
			kept = append(kept, tidied)
		}
	}
	return kept
}

func tidyChord(chord string) (string, bool) {
	steps := strings.Split(strings.ToLower(strings.TrimSpace(chord)), " ")
	if len(steps) > mostSteps {
		return "", false
	}
	for index, step := range steps {
		tidied, valid := tidyStroke(step)
		if !valid {
			return "", false
		}
		steps[index] = tidied
	}
	return strings.Join(steps, " "), true
}

func tidyStroke(stroke string) (string, bool) {
	tokens := strings.Split(stroke, "+")
	key, held := tokens[len(tokens)-1], tokens[:len(tokens)-1]
	var parts []string
	for _, modifier := range modifiers {
		if slices.Contains(held, modifier) {
			parts = append(parts, modifier)
		}
	}
	if len(parts) != len(held) || !validKey(key) {
		return "", false
	}
	return strings.Join(append(parts, key), "+"), true
}

func validKey(key string) bool {
	if slices.Contains(namedKeys, key) || functionKey(key) {
		return true
	}
	letter, _ := utf8.DecodeRuneInString(key)
	return utf8.RuneCountInString(key) == 1 && !unicode.IsSpace(letter) && letter != '+' && !unicode.IsControl(letter)
}

func functionKey(key string) bool {
	digits, found := strings.CutPrefix(key, "f")
	number, err := strconv.ParseUint(digits, 10, 8)
	return found && err == nil && number >= 1 && number <= lastFunction && digits[0] != '0'
}
