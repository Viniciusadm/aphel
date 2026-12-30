package flow

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/clock"
	"aphel/payload"
	"aphel/period"
)

const (
	longestTemplate   = 10_000
	longestOffsetDays = 3650
	redacted          = "[redacted]"

	customAlias = "custom"
	customKey   = "custom_fields"

	dayFormat = time.DateOnly
	oneDay    = 24 * time.Hour
)

var (
	Roots        = []string{"record", "trigger", "automation", "run", "now", "today"}
	TriggerPaths = []string{"type", "event_id", "event_type", "occurred_at", "actor", "changed_fields", "previous", "payload"}

	pathPart    = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	offsetUnits = map[byte]time.Duration{'m': time.Minute, 'h': time.Hour, 'd': oneDay, 'w': 7 * oneDay}
)

type expression struct {
	path   []string
	root   string
	offset time.Duration
}

type segment struct {
	text       string
	expression *expression
}

type template []segment

func parseTemplate(source string) (template, error) {
	if len(source) > longestTemplate {
		return nil, fmt.Errorf("templates can have at most %d characters", longestTemplate)
	}
	var parsed template
	for {
		before, after, found := strings.Cut(source, "{{")
		if !found {
			break
		}
		if before != "" {
			parsed = append(parsed, segment{text: before})
		}
		inside, rest, closed := strings.Cut(after, "}}")
		if !closed {
			return nil, errors.New("has a '{{' without the closing '}}'")
		}
		known, err := parseExpression(inside)
		if err != nil {
			return nil, err
		}
		parsed, source = append(parsed, segment{expression: known}), rest
	}
	if strings.Contains(source, "}}") {
		return nil, errors.New("has a '}}' without the opening '{{'")
	}
	if source != "" {
		parsed = append(parsed, segment{text: source})
	}
	return parsed, nil
}

func parseExpression(source string) (*expression, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, errors.New("has an empty '{{ }}'")
	}
	head, written := source, ""
	if at := strings.IndexAny(source, "+-"); at >= 0 {
		head, written = strings.TrimSpace(source[:at]), strings.TrimSpace(source[at:])
	}
	if head == "now" || head == "today" {
		offset, err := templateOffset(written)
		if err == nil && head == "today" && offset%oneDay != 0 {
			err = errors.New("today accepts only offsets in days or weeks")
		}
		return &expression{root: head, offset: offset}, err
	}
	if written != "" {
		return nil, fmt.Errorf("%s is not valid; only now and today accept offsets", source)
	}
	path := strings.Split(head, ".")
	if slices.ContainsFunc(path, func(part string) bool { return !pathPart.MatchString(part) }) {
		return nil, fmt.Errorf("%s is not a valid path", head)
	}
	return &expression{path: path, root: path[0]}, nil
}

func templateOffset(source string) (time.Duration, error) {
	if source == "" {
		return 0, nil
	}
	sign := time.Duration(1)
	if source[0] == '-' {
		sign = -1
	}
	written := strings.TrimSpace(source[1:])
	if written == "" {
		return 0, errors.New("has an empty offset")
	}
	invalid := fmt.Errorf("%s is not a valid offset (examples: 30m, 2h, 2d, 1w)", source)
	amount, err := strconv.ParseInt(strings.TrimSpace(written[:len(written)-1]), 10, 64)
	unit := offsetUnits[written[len(written)-1]]
	if err != nil || unit == 0 {
		return 0, invalid
	}
	if amount > int64(longestOffsetDays*oneDay/unit) || amount < -int64(longestOffsetDays*oneDay/unit) {
		return 0, fmt.Errorf("offsets can be at most %d days", longestOffsetDays)
	}
	return sign * time.Duration(amount) * unit, nil
}

type Scope struct {
	Record     map[string]any
	Trigger    map[string]any
	Automation map[string]any
	Run        map[string]any
	Now        time.Time
	Zone       *time.Location
	Sensitive  map[string]bool
}

type Rendered struct {
	Value     any
	Masked    any
	Sensitive bool
}

func (s *Scope) Render(config any) (Rendered, error) {
	switch config := config.(type) {
	case string:
		return s.renderText(config)
	case []any:
		values, masks := make([]any, len(config)), make([]any, len(config))
		sensitive := false
		for index, item := range config {
			rendered, err := s.Render(item)
			if err != nil {
				return rendered, err
			}
			values[index], masks[index], sensitive = rendered.Value, rendered.Masked, sensitive || rendered.Sensitive
		}
		return Rendered{values, masks, sensitive}, nil
	case map[string]any:
		values, masks := map[string]any{}, map[string]any{}
		sensitive := false
		for _, key := range slices.Sorted(maps.Keys(config)) {
			rendered, err := s.Render(config[key])
			if err != nil {
				return rendered, err
			}
			values[key], masks[key], sensitive = rendered.Value, rendered.Masked, sensitive || rendered.Sensitive
		}
		return Rendered{values, masks, sensitive}, nil
	}
	return Rendered{Value: config, Masked: config}, nil
}

func (s *Scope) renderText(source string) (Rendered, error) {
	parsed, err := parseTemplate(source)
	if err != nil {
		return Rendered{}, err
	}
	if len(parsed) == 1 && parsed[0].expression != nil {
		value, sensitive := s.evaluate(parsed[0].expression)
		return masked(value, sensitive), nil
	}
	var text strings.Builder
	sensitive := false
	for _, part := range parsed {
		if part.expression == nil {
			text.WriteString(part.text)
			continue
		}
		value, hidden := s.evaluate(part.expression)
		written, err := display(value)
		if err != nil {
			return Rendered{}, err
		}
		text.WriteString(written)
		sensitive = sensitive || hidden
	}
	return masked(text.String(), sensitive), nil
}

func masked(value any, sensitive bool) Rendered {
	if sensitive {
		return Rendered{value, redacted, true}
	}
	return Rendered{Value: value, Masked: value}
}

func display(value any) (string, error) {
	switch value := value.(type) {
	case nil:
		return "", nil
	case string:
		return value, nil
	}
	written, err := payload.Encode(value)
	return string(written), err
}

func (s *Scope) evaluate(known *expression) (value any, sensitive bool) {
	rest := known.path
	if len(rest) > 0 {
		rest = rest[1:]
	}
	switch known.root {
	case "now":
		return clock.Text(s.Now.Add(known.offset)), false
	case "today":
		return period.LocalDay(s.Now, s.Zone).AddDate(0, 0, int(known.offset/oneDay)).Format(dayFormat), false
	case "record":
		return recordValue(s.Record, rest), s.hides(rest)
	case "trigger":
		sensitive := len(rest) > 0 && rest[0] == "payload" || len(rest) > 1 && rest[0] == "previous" && s.Sensitive[rest[1]]
		return lookup(s.Trigger, rest), sensitive
	case "automation":
		return lookup(s.Automation, rest), false
	case "run":
		return lookup(s.Run, rest), false
	}
	return nil, false
}

func (s *Scope) hides(rest []string) bool {
	if len(rest) > 0 && (rest[0] == customAlias || rest[0] == customKey) {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return len(s.Sensitive) > 0
	}
	return s.Sensitive[rest[0]]
}

func lookup(value any, path []string) any {
	for _, part := range path {
		switch within := value.(type) {
		case map[string]any:
			value = within[part]
		case []any:
			index, err := strconv.ParseUint(part, 10, 31)
			if err != nil || int(index) >= len(within) {
				return nil
			}
			value = within[index]
		default:
			return nil
		}
	}
	return value
}

func recordValue(record map[string]any, rest []string) any {
	if len(rest) > 0 && rest[0] == customAlias {
		return lookup(record, append([]string{customKey}, rest[1:]...))
	}
	if len(rest) == 1 && rest[0] == "title" {
		if _, given := record["title"]; !given {
			return record["name"]
		}
	}
	return lookup(record, rest)
}
