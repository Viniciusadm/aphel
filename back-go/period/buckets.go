package period

import "time"

type Granularity string

const (
	ByDay     Granularity = "day"
	ByWeek    Granularity = "week"
	ByMonth   Granularity = "month"
	ByQuarter Granularity = "quarter"
	ByYear    Granularity = "year"
)

const mostBuckets = 5000

var Granularities = []Granularity{ByDay, ByWeek, ByMonth, ByQuarter, ByYear}

func (Granularity) Choices() []string { return []string{"day", "week", "month", "quarter", "year"} }

func (g Granularity) Start(day time.Time) time.Time {
	year, month, _ := day.Date()
	switch g {
	case ByWeek:
		return day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
	case ByMonth:
		return date(year, month, 1)
	case ByQuarter:
		return date(year, (month-1)/3*3+1, 1)
	case ByYear:
		return date(year, time.January, 1)
	}
	return day
}

func (g Granularity) Next(start time.Time) time.Time {
	switch g {
	case ByWeek:
		return start.AddDate(0, 0, 7)
	case ByMonth:
		return start.AddDate(0, 1, 0)
	case ByQuarter:
		return start.AddDate(0, 3, 0)
	case ByYear:
		return start.AddDate(1, 0, 0)
	}
	return start.AddDate(0, 0, 1)
}

func (g Granularity) Buckets(from, to time.Time) []string {
	var keys []string
	for cursor := g.Start(from); !cursor.After(to) && len(keys) < mostBuckets; cursor = g.Next(cursor) {
		keys = append(keys, cursor.Format(DayLayout))
	}
	return keys
}

type Offset struct {
	Until   *time.Time
	Seconds int
}

func offsetAt(zone *time.Location, moment time.Time) int {
	_, seconds := moment.In(zone).Zone()
	return seconds
}

func Offsets(zone *time.Location, from, until time.Time) []Offset {
	var offsets []Offset
	current, cursor := offsetAt(zone, from), from
	for cursor.Before(until) {
		_, ends := cursor.In(zone).ZoneBounds()
		if ends.IsZero() || !ends.Before(until) {
			break
		}
		if next := offsetAt(zone, ends); next != current {
			changed := ends.UTC()
			offsets = append(offsets, Offset{&changed, current})
			current = next
		}
		cursor = ends
	}
	return append(offsets, Offset{Seconds: current})
}
