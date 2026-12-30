package imports

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"aphel/clock"
	"aphel/contracts/imports"
	"aphel/field"
)

type lookup int

const (
	noLookup lookup = iota
	byMemberEmail
	byTeamName
	byRecordLabel
)

type cell struct {
	value  any
	lookup lookup
	text   string
	target string
}

var (
	yearFirst = regexp.MustCompile(`^(\d{1,4})([-/])(\d{1,2})([-/])(\d{1,2})$`)
	dayFirst  = regexp.MustCompile(`^(\d{1,2})([-/.])(\d{1,2})([-/.])(\d{1,4})$`)
	hours     = regexp.MustCompile(`^(\d{1,2}):(\d{1,2})(?::(\d{1,2}))?$`)

	trueWords  = []string{"sim", "s", "yes", "y", "true", "1", "x", "verdadeiro", "v"}
	falseWords = []string{"nao", "n", "no", "false", "0", "falso", "f"}
)

func coerce(definition *field.Definition, raw string, zone *time.Location) (*cell, error) {
	written := strings.TrimSpace(raw)
	if written == "" {
		return nil, nil
	}
	isID := func(text string) bool { _, valid := clock.ParseID(text); return valid }
	found := &cell{value: written}
	var err error
	switch definition.Type {
	case field.Number, field.Currency:
		found.value, err = numberIn(written)
	case field.Date:
		var day time.Time
		day, err = dateIn(written)
		found.value = day.Format(time.DateOnly)
	case field.DateTime:
		found.value, err = momentIn(written, zone)
	case field.Checkbox:
		found.value, err = boolIn(written)
	case field.Select:
		found.value, err = optionIn(definition, written)
	case field.MultiSelect:
		found.value, err = eachIn(written, func(item string) (string, error) { return optionIn(definition, item) })
	case field.References:
		found.value, err = eachIn(written, func(item string) (string, error) {
			if !isID(item) {
				return "", field.Problem(item + " is not an identifier")
			}
			return item, nil
		})
	case field.User:
		if !isID(written) {
			if !strings.Contains(written, "@") {
				return nil, field.Problem("must be the email of a member of the organization")
			}
			found.lookup, found.text = byMemberEmail, strings.ToLower(written)
		}
	case field.Team:
		if !isID(written) {
			found.lookup, found.text = byTeamName, written
		}
	case field.Record:
		if !isID(written) {
			if definition.Config.Target == "" {
				return nil, field.Problem("must be a record id")
			}
			found.lookup, found.text, found.target = byRecordLabel, written, definition.Config.Target
		}
	case field.File, field.Image:
		return nil, field.Problem("files cannot be imported; attach them to the record")
	}
	return found, err
}

func numberIn(text string) (string, error) {
	invalid := field.Problem("must be a number")
	if strings.ContainsFunc(text, func(letter rune) bool { return unicode.IsLetter(letter) && letter != 'R' && letter != 'r' }) {
		return "", invalid
	}
	cleaned := strings.Map(func(letter rune) rune {
		if letter >= '0' && letter <= '9' || strings.ContainsRune(".,-+", letter) {
			return letter
		}
		return -1
	}, text)
	dot, comma := strings.LastIndexByte(cleaned, '.'), strings.LastIndexByte(cleaned, ',')
	switch {
	case dot >= 0 && comma > dot:
		cleaned = strings.ReplaceAll(strings.ReplaceAll(cleaned, ".", ""), ",", ".")
	case dot >= 0 && comma >= 0 || strings.Count(cleaned, ",") > 1:
		cleaned = strings.ReplaceAll(cleaned, ",", "")
	case comma >= 0:
		cleaned = strings.ReplaceAll(cleaned, ",", ".")
	case strings.Count(cleaned, ".") > 1:
		cleaned = strings.ReplaceAll(cleaned, ".", "")
	}
	cleaned = strings.TrimLeft(cleaned, "+")
	if _, err := strconv.ParseFloat(cleaned, 64); err != nil {
		return "", invalid
	}
	return cleaned, nil
}

func dateIn(text string) (time.Time, error) {
	invalid := field.Problem("must be a date such as 31/12/2026 or 2026-12-31")
	if end := strings.IndexAny(text, "T "); end >= 0 {
		text = text[:end]
	}
	year, month, day := "", "", ""
	if parts := yearFirst.FindStringSubmatch(text); parts != nil && parts[2] == parts[4] {
		year, month, day = parts[1], parts[3], parts[5]
	} else if parts := dayFirst.FindStringSubmatch(text); parts != nil && parts[2] == parts[4] {
		day, month, year = parts[1], parts[3], parts[5]
	} else {
		return time.Time{}, invalid
	}
	numbers := [3]int{}
	for index, part := range []string{year, month, day} {
		numbers[index], _ = strconv.Atoi(part)
	}
	found := time.Date(numbers[0], time.Month(numbers[1]), numbers[2], 0, 0, 0, 0, time.UTC)
	if int(found.Month()) != numbers[1] || found.Day() != numbers[2] {
		return time.Time{}, invalid
	}
	return found, nil
}

func momentIn(text string, zone *time.Location) (string, error) {
	if found, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return field.MomentText(found.UTC()), nil
	}
	invalid := field.Problem("must be a date and time such as 31/12/2026 14:30")
	written, rest := text, ""
	if end := strings.IndexAny(text, " T"); end >= 0 {
		written, rest = text[:end], strings.TrimSpace(text[end+1:])
	}
	day, err := dateIn(written)
	if err != nil {
		return "", invalid
	}
	clockwise := [3]int{}
	if rest != "" {
		parts := hours.FindStringSubmatch(rest)
		if parts == nil {
			return "", invalid
		}
		for index, part := range parts[1:] {
			clockwise[index], _ = strconv.Atoi(part)
		}
		if clockwise[0] > 23 || clockwise[1] > 59 || clockwise[2] > 59 {
			return "", invalid
		}
	}
	found := time.Date(day.Year(), day.Month(), day.Day(), clockwise[0], clockwise[1], clockwise[2], 0, zone)
	if found.Hour() != clockwise[0] || found.Minute() != clockwise[1] {
		return "", invalid
	}
	if earlier := found.Add(-time.Hour); earlier.Hour() == found.Hour() && earlier.Minute() == found.Minute() {
		found = earlier
	}
	return field.MomentText(found.UTC()), nil
}

func boolIn(text string) (bool, error) {
	normalized := imports.NormalizeLabel(text)
	switch {
	case slices.Contains(trueWords, normalized):
		return true, nil
	case slices.Contains(falseWords, normalized):
		return false, nil
	}
	return false, field.Problem("must be sim or não")
}

func optionIn(definition *field.Definition, text string) (string, error) {
	text = strings.TrimSpace(text)
	normalized := imports.NormalizeLabel(text)
	for _, matches := range []func(*field.Option) bool{
		func(option *field.Option) bool {
			return option.Value == text || imports.NormalizeLabel(option.Label) == normalized
		},
		func(option *field.Option) bool { return imports.NormalizeLabel(option.Value) == normalized },
	} {
		for index := range definition.Options {
			if option := &definition.Options[index]; option.Active && matches(option) {
				return option.Value, nil
			}
		}
	}
	return "", field.Problem(fmt.Sprintf("option %q does not exist", text))
}

func eachIn(text string, parse func(string) (string, error)) ([]any, error) {
	separators := ","
	if strings.ContainsAny(text, ";|") {
		separators = ";|"
	}
	items := []any{}
	for item := range strings.FieldsFuncSeq(text, func(letter rune) bool { return strings.ContainsRune(separators, letter) }) {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		parsed, err := parse(item)
		if err != nil {
			return nil, err
		}
		items = append(items, parsed)
	}
	return items, nil
}
