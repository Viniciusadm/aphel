package flow

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/fault"
	"aphel/field"
	"aphel/fields"
	"aphel/period"
)

func Instant(value any) *time.Time {
	written, _ := value.(string)
	parsed, err := time.Parse(time.RFC3339, written)
	if err != nil {
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

func stored(data map[string]any, set *fields.Set, key string) (text string, known *fields.Resolved) {
	if known = set.Find(key); known == nil {
		return "", nil
	}
	value := data[key]
	if known.Custom() {
		custom, _ := data[customKey].(map[string]any)
		value = custom[key]
	}
	text, _ = value.(string)
	return strings.TrimSpace(text), known
}

func localInstant(day time.Time, at time.Duration, zone *time.Location) time.Time {
	written := day.Add(at)
	if found, exists := period.Earliest(written, zone); exists {
		return found
	}
	return written
}

func instantOf(text string, kind field.Type, at time.Duration, zone *time.Location) *time.Time {
	switch kind {
	case field.DateTime:
		return Instant(text)
	case field.Date:
		if len(text) < len(dayFormat) {
			return nil
		}
		day, err := time.Parse(dayFormat, text[:len(dayFormat)])
		if err != nil {
			return nil
		}
		found := localInstant(day, at, zone)
		return &found
	}
	return nil
}

func isDate(kind field.Type) bool { return kind.Among(field.Date, field.DateTime) }

func (s *Step) ResumeAt(data map[string]any, set *fields.Set, zone *time.Location, now time.Time) (*time.Time, error) {
	if s.Duration != nil {
		length, valid := automation.ParseDuration(*s.Duration)
		if !valid {
			return nil, errors.New("duration " + automation.DurationProblem)
		}
		at := now.Add(length)
		return &at, nil
	}
	if s.UntilField == nil {
		return nil, errors.New("the wait needs a duration or an until_field")
	}
	text, known := stored(data, set, *s.UntilField)
	if known == nil {
		return nil, fmt.Errorf("%s is not a field of this record type", *s.UntilField)
	}
	offset := time.Duration(0)
	if s.Offset != nil {
		parsed, valid := automation.ParseOffset(*s.Offset)
		if !valid {
			return nil, errors.New("offset " + automation.OffsetProblem)
		}
		offset = parsed
	}
	at := instantOf(text, known.Type, 0, zone)
	if at != nil {
		*at = at.Add(offset)
	}
	return at, nil
}

func (d *Definition) WaitProblems(set *fields.Set, problems *fault.Problems) {
	for index := range d.Steps {
		step, path := &d.Steps[index], StepPath(index)
		switch step.Kind {
		case Wait:
			step.waitProblems(set, path, problems)
		case WaitUntil:
			if _, valid := automation.ParseDuration(step.Timeout); !valid {
				problems.Check(path+".timeout", automation.DurationProblem)
			}
		}
	}
}

func (s *Step) waitProblems(set *fields.Set, path string, problems *fault.Problems) {
	if (s.Duration == nil) == (s.UntilField == nil) {
		problems.Check(path, "must have exactly one of duration or until_field")
		return
	}
	if s.Duration != nil {
		if _, valid := automation.ParseDuration(*s.Duration); !valid {
			problems.Check(path+".duration", automation.DurationProblem)
		}
		if s.Offset != nil {
			problems.Check(path+".offset", "can only be used with until_field")
		}
		return
	}
	if known := set.Active(*s.UntilField); known == nil {
		problems.Check(path+".until_field", "is not a field of this record type")
	} else if !isDate(known.Type) {
		problems.Check(path+".until_field", "must be a date or date and time field")
	}
	if s.Offset != nil {
		if _, valid := automation.ParseOffset(*s.Offset); !valid {
			problems.Check(path+".offset", automation.OffsetProblem)
		}
	}
}

func DeadlineText(at *time.Time) any {
	if at == nil {
		return nil
	}
	return clock.Text(*at)
}
