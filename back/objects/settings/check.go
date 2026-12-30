package settings

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"aphel/fault"
	"aphel/field"
	fieldsettings "aphel/fields/settings"
	"aphel/httpapi"
)

const (
	longestLabel       = 80
	longestDescription = 500
	longestIcon        = 48
	longestRelationKey = 48
)

var iconShape = regexp.MustCompile(`^[a-z0-9-]{1,48}$`)

func label(written, path string, problems *fault.Problems) string {
	text := strings.TrimSpace(written)
	if text == "" || utf8.RuneCountInString(text) > longestLabel {
		problems.Check(path, fmt.Sprintf("must have between 1 and %d characters", longestLabel))
	}
	return text
}

func optional(written *string, problem func(string) string, path string, problems *fault.Problems) *string {
	text := httpapi.Trimmed(written)
	if text == "" {
		return nil
	}
	if found := problem(text); found != "" {
		problems.Check(path, found)
	}
	return &text
}

func descriptionProblem(text string) string {
	if utf8.RuneCountInString(text) > longestDescription {
		return fmt.Sprintf("must have at most %d characters", longestDescription)
	}
	return ""
}

func iconProblem(text string) string {
	if !iconShape.MatchString(text) {
		return fmt.Sprintf("must have up to %d lowercase letters, digits or hyphens", longestIcon)
	}
	return ""
}

func color(written *string, problems *fault.Problems) *string {
	if httpapi.Trimmed(written) == "" {
		return nil
	}
	known, problem := fieldsettings.Color(written)
	if problem != "" {
		problems.Check("color", "must be a color like #1f6feb")
	}
	return known
}

func relationKey(written, path string, problems *fault.Problems) string {
	key := strings.TrimSpace(written)
	if !field.Identifier(key, longestRelationKey) {
		problems.Check(path, fmt.Sprintf("must have up to %d lowercase letters, digits or underscores and start with a letter", longestRelationKey))
		return ""
	}
	return key
}
