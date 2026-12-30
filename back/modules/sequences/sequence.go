package sequences

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"aphel/clock"
	"aphel/fault"
	"aphel/worktime"
)

const (
	sequenceKind = "sequences.sequence"

	usualOpening = minute(8 * 60)
	usualClosing = minute(18 * 60)
	usualLimit   = 50
	highestLimit = 2000
	longestWait  = 365
	mostSteps    = 30
	dayMinutes   = minute(24 * 60)

	longestName        = 200
	longestDescription = 1000
	longestSubject     = 998
	longestTitle       = 200
	largestBody        = 512 * 1024
)

type stepKind string

const (
	autoEmail   stepKind = "auto_email"
	manualEmail stepKind = "manual_email"
	call        stepKind = "call"
	linkedin    stepKind = "linkedin"
	task        stepKind = "task"
	wait        stepKind = "wait"
)

var stepKinds = []string{string(autoEmail), string(manualEmail), string(call), string(linkedin), string(task), string(wait)}

func (stepKind) Choices() []string { return stepKinds }

func (k stepKind) email() bool { return k == autoEmail || k == manualEmail }

func (k stepKind) activityType() string {
	switch k {
	case manualEmail:
		return "email"
	case call:
		return "call"
	}
	return "task"
}

type minute int

func (m minute) MarshalJSON() ([]byte, error) { return json.Marshal(worktime.ClockText(int(m))) }

type step struct {
	ID         string   `db:"id,key" json:"id"`
	SequenceID string   `db:"sequence_id" json:"-"`
	Position   uint32   `db:"position" json:"position"`
	Kind       stepKind `db:"kind" json:"kind"`
	WaitDays   uint32   `db:"wait_days" json:"wait_days"`
	TemplateID *string  `db:"template_id" json:"template_id"`
	Subject    string   `db:"subject" json:"subject"`
	HTML       *string  `db:"body_html" json:"body_html"`
	Title      string   `db:"title" json:"title"`
}

type counts struct {
	Active    uint64 `json:"active"`
	Paused    uint64 `json:"paused"`
	Completed uint64 `json:"completed"`
	Exited    uint64 `json:"exited"`
}

type sequence struct {
	ID          string       `db:"id,key" json:"id"`
	Key         string       `db:"key" json:"key"`
	Name        string       `db:"name" json:"name"`
	Description *string      `db:"description" json:"description"`
	Active      bool         `db:"is_active" json:"is_active"`
	Opening     minute       `db:"window_start_minute" json:"window_start"`
	Closing     minute       `db:"window_end_minute" json:"window_end"`
	DailyLimit  uint32       `db:"daily_limit" json:"daily_limit"`
	Steps       []step       `json:"steps"`
	Enrollments counts       `json:"enrollments"`
	CreatedBy   *string      `db:"created_by,fixed" json:"created_by"`
	UpdatedBy   *string      `db:"updated_by" json:"updated_by"`
	CreatedAt   clock.Moment `db:"created_at,fixed" json:"created_at"`
	UpdatedAt   clock.Moment `db:"updated_at" json:"updated_at"`
}

func (s *sequence) has(wanted func(stepKind) bool) bool {
	return slices.ContainsFunc(s.Steps, func(one step) bool { return wanted(one.Kind) })
}

func (s *sequence) sends() bool { return s.has(func(kind stepKind) bool { return kind == autoEmail }) }

func (s *sequence) runs() bool { return s.has(func(kind stepKind) bool { return kind != wait }) }

func (s *sequence) hours(zone *time.Location) *worktime.WorkingTime {
	week := make([]worktime.Interval, 5)
	for index := range week {
		week[index] = worktime.Interval{Weekday: index + 1, Start: int(s.Opening), End: int(s.Closing)}
	}
	return worktime.New(zone, week)
}

func (s *sequence) snapshot() map[string]any {
	steps := make([]map[string]any, len(s.Steps))
	for index := range s.Steps {
		one := &s.Steps[index]
		steps[index] = map[string]any{
			"kind": one.Kind, "wait_days": one.WaitDays, "template_id": one.TemplateID, "subject": one.Subject, "has_body": one.HTML != nil && *one.HTML != "", "title": one.Title,
		}
	}
	return map[string]any{
		"key": s.Key, "name": s.Name, "description": s.Description, "is_active": s.Active, "window_start": s.Opening, "window_end": s.Closing,
		"daily_limit": s.DailyLimit, "steps": steps,
	}
}

func report(problems *fault.Problems, field, message string) {
	*problems = append(*problems, fault.Violation{Field: field, Message: message})
}

func nameOf(written string, problems *fault.Problems) (name string, valid bool) {
	name = strings.Join(strings.Fields(written), " ")
	switch {
	case name == "":
		report(problems, "name", "must not be empty")
	case utf8.RuneCountInString(name) > longestName:
		report(problems, "name", "must have at most 200 characters")
	default:
		return name, true
	}
	return written, false
}

func (s *sequence) openBetween(opening, closing *string, problems *fault.Problems) {
	from, to, valid := s.Opening, s.Closing, true
	for _, side := range []struct {
		field   string
		written *string
		target  *minute
	}{{"window_start", opening, &from}, {"window_end", closing, &to}} {
		if side.written == nil {
			continue
		}
		parsed, known := worktime.ParseClock(*side.written)
		if !known {
			report(problems, side.field, "must be a time as HH:MM")
			valid = false
		}
		*side.target = minute(parsed)
	}
	switch {
	case !valid:
	case from >= dayMinutes || to > dayMinutes:
		report(problems, "window_end", "must be a time of the day")
	case from >= to:
		report(problems, "window_end", "the window must end after it starts")
	default:
		s.Opening, s.Closing = from, to
	}
}

func (s *sequence) limitTo(emails uint32, problems *fault.Problems) {
	if emails < 1 || emails > highestLimit {
		report(problems, "daily_limit", "must be between 1 and 2000")
		return
	}
	s.DailyLimit = emails
}
