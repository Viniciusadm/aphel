package period

import (
	"errors"
	"slices"
	"time"
)

type Preset string

const (
	Today       Preset = "today"
	Yesterday   Preset = "yesterday"
	Last7Days   Preset = "last_7_days"
	Last30Days  Preset = "last_30_days"
	Week        Preset = "week"
	LastWeek    Preset = "last_week"
	Month       Preset = "month"
	LastMonth   Preset = "last_month"
	Quarter     Preset = "quarter"
	LastQuarter Preset = "last_quarter"
	Year        Preset = "year"
	LastYear    Preset = "last_year"
	Custom      Preset = "custom"
)

const (
	LongestCustom = 731
	DayLayout     = "2006-01-02"
)

var Presets = []Preset{Today, Yesterday, Last7Days, Last30Days, Week, LastWeek, Month, LastMonth, Quarter, LastQuarter, Year, LastYear, Custom}

var (
	ErrMissingRange  = errors.New("a custom period requires from and to")
	ErrInvertedRange = errors.New("the period ends before it starts")
	ErrRangeTooLong  = errors.New("the period is too long")
)

func (Preset) Choices() []string {
	names := make([]string, len(Presets))
	for index, preset := range Presets {
		names[index] = string(preset)
	}
	return names
}

func (p Preset) Known() bool { return slices.Contains(Presets, p) }

type Selection struct {
	Preset   Preset
	From, To *time.Time
}

type Period struct {
	Preset       Preset
	From, To     time.Time
	Starts, Ends time.Time
	zone         *time.Location
}

func StartOfDay(zone *time.Location, day time.Time) time.Time {
	year, month, number := day.Date()
	start := time.Date(year, month, number, 0, 0, 0, 0, zone)
	if start.Day() != number {
		start = time.Date(year, month, number, 1, 0, 0, 0, zone)
	}
	return start.UTC()
}

func LocalDay(now time.Time, zone *time.Location) time.Time {
	year, month, day := now.In(zone).Date()
	return date(year, month, day)
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func Between(zone *time.Location, preset Preset, from, to time.Time) Period {
	return Period{preset, from, to, StartOfDay(zone, from), StartOfDay(zone, to.AddDate(0, 0, 1)), zone}
}

func (p Period) Days() int { return int(p.To.Sub(p.From)/(24*time.Hour)) + 1 }

func (p Period) wholeMonths() int {
	after := p.To.AddDate(0, 0, 1)
	if p.From.Day() != 1 || after.Day() != 1 {
		return 0
	}
	return max((after.Year()-p.From.Year())*12+int(after.Month())-int(p.From.Month()), 0)
}

func (p Period) Previous() Period {
	from, to := p.From.AddDate(0, 0, -p.Days()), p.From.AddDate(0, 0, -1)
	if months := p.wholeMonths(); months > 0 {
		from = p.From.AddDate(0, -months, 0)
	}
	return Between(p.zone, p.Preset, from, to)
}

func (s Selection) Resolve(now time.Time, zone *time.Location) (Period, error) {
	if s.Preset != Custom {
		from, to := s.Preset.span(LocalDay(now, zone))
		return Between(zone, s.Preset, from, to), nil
	}
	if s.From == nil || s.To == nil {
		return Period{}, ErrMissingRange
	}
	if s.To.Before(*s.From) {
		return Period{}, ErrInvertedRange
	}
	custom := Between(zone, Custom, *s.From, *s.To)
	if custom.Days() > LongestCustom {
		return Period{}, ErrRangeTooLong
	}
	return custom, nil
}

func (p Preset) span(today time.Time) (from, to time.Time) {
	months := func(first time.Time, back, length int) (time.Time, time.Time) {
		first = first.AddDate(0, back, 0)
		return first, first.AddDate(0, length, -1)
	}
	switch p {
	case Yesterday:
		day := today.AddDate(0, 0, -1)
		return day, day
	case Last7Days:
		return today.AddDate(0, 0, -6), today
	case Last30Days:
		return today.AddDate(0, 0, -29), today
	case Week:
		monday := ByWeek.Start(today)
		return monday, monday.AddDate(0, 0, 6)
	case LastWeek:
		monday := ByWeek.Start(today).AddDate(0, 0, -7)
		return monday, monday.AddDate(0, 0, 6)
	case Month:
		return months(ByMonth.Start(today), 0, 1)
	case LastMonth:
		return months(ByMonth.Start(today), -1, 1)
	case Quarter:
		return months(ByQuarter.Start(today), 0, 3)
	case LastQuarter:
		return months(ByQuarter.Start(today), -3, 3)
	case Year:
		return months(ByYear.Start(today), 0, 12)
	case LastYear:
		return months(ByYear.Start(today), -12, 12)
	}
	return today, today
}

func Earliest(clock time.Time, zone *time.Location) (found time.Time, exists bool) {
	written := time.Date(clock.Year(), clock.Month(), clock.Day(), clock.Hour(), clock.Minute(), clock.Second(), clock.Nanosecond(), time.UTC)
	for _, around := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		candidate := written.Add(-time.Duration(offsetAt(zone, written.Add(around))) * time.Second)
		if time.Duration(offsetAt(zone, candidate))*time.Second != written.Sub(candidate) {
			continue
		}
		if !exists || candidate.Before(found) {
			found, exists = candidate, true
		}
	}
	return found, exists
}

func AddMonths(day time.Time, months int) time.Time {
	first := date(day.Year(), day.Month()+time.Month(months), 1)
	return first.AddDate(0, 0, min(day.Day(), first.AddDate(0, 1, -1).Day())-1)
}
