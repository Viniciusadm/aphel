package worktime

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"aphel/fault"
	"aphel/payload"
)

const (
	mostIntervals = 28
	dayMinutes    = 24 * 60
	usualOpening  = 9 * 60
	usualClosing  = 18 * 60
)

type WeeklyHoursEntry struct {
	payload.Strict
	Weekday int    `json:"weekday"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type Interval struct {
	Weekday int `json:"weekday"`
	Start   int `json:"start_minute"`
	End     int `json:"end_minute"`
}

func ClockText(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60, minute%60) }

func ParseClock(written string) (int, bool) {
	hour, minute, found := strings.Cut(strings.TrimSpace(written), ":")
	if !found || len(hour) != 2 || len(minute) != 2 {
		return 0, false
	}
	hours, err := strconv.ParseUint(hour, 10, 16)
	if err != nil {
		return 0, false
	}
	minutes, err := strconv.ParseUint(minute, 10, 16)
	if err != nil || minutes > 59 || hours > 24 || hours == 24 && minutes > 0 {
		return 0, false
	}
	return int(hours*60 + minutes), true
}

func (i Interval) Entry() WeeklyHoursEntry {
	return WeeklyHoursEntry{Weekday: i.Weekday, Start: ClockText(i.Start), End: ClockText(i.End)}
}

func (i Interval) Summary() string {
	return fmt.Sprintf("%d %s-%s", i.Weekday, ClockText(i.Start), ClockText(i.End))
}

func week(from, to, opening, closing int) []Interval {
	var days []Interval
	for weekday := from; weekday <= to; weekday++ {
		days = append(days, Interval{weekday, opening, closing})
	}
	return days
}

func BusinessWeek() []Interval { return week(1, 5, usualOpening, usualClosing) }

func Entries(intervals []Interval) []WeeklyHoursEntry {
	entries := make([]WeeklyHoursEntry, len(intervals))
	for index, interval := range intervals {
		entries[index] = interval.Entry()
	}
	return entries
}

func FromEntries(entries []WeeklyHoursEntry) []Interval {
	intervals := make([]Interval, 0, len(entries))
	for _, entry := range entries {
		start, opens := ParseClock(entry.Start)
		end, closes := ParseClock(entry.End)
		if opens && closes {
			intervals = append(intervals, Interval{entry.Weekday, start, end})
		}
	}
	return intervals
}

func sorted(intervals []Interval) []Interval {
	slices.SortStableFunc(intervals, func(left, right Interval) int {
		return cmp.Or(cmp.Compare(left.Weekday, right.Weekday), cmp.Compare(left.Start, right.Start))
	})
	return intervals
}

func Check(field string, entries []WeeklyHoursEntry, problems *fault.Problems) []Interval {
	if len(entries) > mostIntervals {
		problems.Check(field, fmt.Sprintf("at most %d intervals", mostIntervals))
		return nil
	}
	intervals := make([]Interval, 0, len(entries))
	for index, entry := range entries {
		path := fmt.Sprintf("%s.%d", field, index)
		if entry.Weekday < 1 || entry.Weekday > 7 {
			problems.Check(path+".weekday", "must be between 1 (Monday) and 7 (Sunday)")
			continue
		}
		start, opens := ParseClock(entry.Start)
		end, closes := ParseClock(entry.End)
		switch {
		case !opens || !closes:
			problems.Check(path, "start and end must be times in the HH:MM format")
		case start >= end:
			problems.Check(path, "end must be after start")
		default:
			intervals = append(intervals, Interval{entry.Weekday, start, end})
		}
	}
	sorted(intervals)
	for index := 1; index < len(intervals); index++ {
		if before, after := intervals[index-1], intervals[index]; before.Weekday == after.Weekday && after.Start < before.End {
			problems.Check(field, "intervals of the same weekday cannot overlap")
			break
		}
	}
	return intervals
}
