package automation

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"aphel/change"
	"aphel/fault"
	"aphel/query"
)

const (
	DurationProblem = "must be a number followed by m, h, d or w (for example 30m, 2d or 1w), up to 3650 days"
	OffsetProblem   = "must be a number followed by m, h, d or w, optionally signed (for example -3d or +2h), up to 3650 days"

	LongestDays = 3650

	day = 24 * time.Hour
)

var (
	magnitude = regexp.MustCompile(`^([0-9]+)([mhdw])$`)
	units     = map[string]time.Duration{"m": time.Minute, "h": time.Hour, "d": day, "w": 7 * day}
)

func ParseDuration(written string) (time.Duration, bool) {
	parts := magnitude.FindStringSubmatch(strings.TrimSpace(written))
	if parts == nil {
		return 0, false
	}
	amount, err := strconv.ParseInt(parts[1], 10, 64)
	unit := units[parts[2]]
	if err != nil || amount > int64(LongestDays*day/unit) {
		return 0, false
	}
	return time.Duration(amount) * unit, true
}

func ParseOffset(written string) (time.Duration, bool) {
	written = strings.TrimSpace(written)
	if rest, negative := strings.CutPrefix(written, "-"); negative {
		offset, ok := ParseDuration(rest)
		return -offset, ok
	}
	return ParseDuration(strings.TrimPrefix(written, "+"))
}

type Due struct {
	Field    string
	Fallback string
	Offset   time.Duration
	At       *time.Duration
	KeyField string
}

type Schedule struct {
	Expression string
	Filter     *query.Filter
	SegmentID  string
}

type Plan struct {
	Due      *Due
	Schedule *Schedule
}

type CatchUp struct {
	Types    []string
	Event    string
	EventKey func(event *change.Event) string
	Filter   func(key string) *query.Filter
}

type TimePlanner struct {
	Trigger string
	Plan    func(ctx context.Context, spec *TriggerSpec) (*Plan, fault.Problems)
	CatchUp *CatchUp
}
