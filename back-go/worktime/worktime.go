package worktime

import (
	"maps"
	"slices"
	"time"

	"aphel/period"
)

const (
	searchedDays = 3 * 366
	anyLeapYear  = 2000
)

type ClosedDay struct {
	Date   time.Time
	Yearly bool
}

type yearDay struct {
	month time.Month
	day   int
}

type Span struct{ From, To time.Time }

type WorkingTime struct {
	Zone   *time.Location
	Weekly []Interval
	dates  map[time.Time]bool
	yearly map[yearDay]bool
}

func New(zone *time.Location, weekly []Interval, closed ...ClosedDay) *WorkingTime {
	open := &WorkingTime{Zone: zone, Weekly: sorted(slices.Clone(weekly)), dates: map[time.Time]bool{}, yearly: map[yearDay]bool{}}
	return open.Close(closed...)
}

func AlwaysOpen(zone *time.Location) *WorkingTime { return New(zone, week(1, 7, 0, dayMinutes)) }

func dateOf(moment time.Time) time.Time {
	year, month, day := moment.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func yearDayOf(date time.Time) yearDay { return yearDay{date.Month(), date.Day()} }

func (w *WorkingTime) Close(days ...ClosedDay) *WorkingTime {
	for _, closed := range days {
		if closed.Yearly {
			w.yearly[yearDayOf(closed.Date)] = true
			continue
		}
		w.dates[dateOf(closed.Date)] = true
	}
	return w
}

func (w *WorkingTime) ClosedDays() []ClosedDay {
	var days []ClosedDay
	for _, date := range slices.SortedFunc(maps.Keys(w.dates), time.Time.Compare) {
		days = append(days, ClosedDay{Date: date})
	}
	var yearly []time.Time
	for closed := range w.yearly {
		yearly = append(yearly, time.Date(anyLeapYear, closed.month, closed.day, 0, 0, 0, 0, time.UTC))
	}
	slices.SortFunc(yearly, time.Time.Compare)
	for _, date := range yearly {
		days = append(days, ClosedDay{Date: date, Yearly: true})
	}
	return days
}

func (w *WorkingTime) Closed(date time.Time) bool {
	return w.dates[dateOf(date)] || w.yearly[yearDayOf(date)]
}

func (w *WorkingTime) LocalDate(moment time.Time) time.Time { return dateOf(moment.In(w.Zone)) }

func (w *WorkingTime) at(date time.Time, minute int) (time.Time, bool) {
	return period.Earliest(date.Add(time.Duration(minute)*time.Minute), w.Zone)
}

func weekdayOf(date time.Time) int { return (int(date.Weekday())+6)%7 + 1 }

func (w *WorkingTime) Day(date time.Time) []Span {
	if w.Closed(date) {
		return nil
	}
	var spans []Span
	for _, interval := range w.Weekly {
		if interval.Weekday != weekdayOf(date) {
			continue
		}
		opening, opens := w.at(date, interval.Start)
		closing, closes := w.at(date, interval.End)
		if opens && closes && opening.Before(closing) {
			spans = append(spans, Span{opening, closing})
		}
	}
	return spans
}

func later(left, right time.Time) time.Time {
	if left.After(right) {
		return left
	}
	return right
}

func earlier(left, right time.Time) time.Time {
	if left.Before(right) {
		return left
	}
	return right
}

func (w *WorkingTime) Between(from, to time.Time) []Span {
	if !from.Before(to) {
		return nil
	}
	var open []Span
	last := w.LocalDate(to).AddDate(0, 0, 1)
	for day := w.LocalDate(from).AddDate(0, 0, -1); !day.After(last); day = day.AddDate(0, 0, 1) {
		for _, span := range w.Day(day) {
			if span = (Span{later(span.From, from), earlier(span.To, to)}); span.From.Before(span.To) {
				open = append(open, span)
			}
		}
	}
	return open
}

func (w *WorkingTime) Elapsed(from, to time.Time) (total time.Duration) {
	for _, span := range w.Between(from, to) {
		total += span.To.Sub(span.From)
	}
	return total
}

func (w *WorkingTime) IsOpen(moment time.Time) bool {
	return slices.ContainsFunc(w.Day(w.LocalDate(moment)), func(span Span) bool {
		return !span.From.After(moment) && moment.Before(span.To)
	})
}

func (w *WorkingTime) Add(start time.Time, amount time.Duration) (time.Time, bool) {
	remaining := max(amount, 0)
	first := w.LocalDate(start).AddDate(0, 0, -1)
	for offset := range searchedDays + 1 {
		for _, span := range w.Day(first.AddDate(0, 0, offset)) {
			opening := later(span.From, start)
			if !opening.Before(span.To) {
				continue
			}
			available := span.To.Sub(opening)
			if remaining <= available {
				return opening.Add(remaining), true
			}
			remaining -= available
		}
	}
	return time.Time{}, false
}

func (w *WorkingTime) NextOpen(moment time.Time) (time.Time, bool) { return w.Add(moment, 0) }

func (w *WorkingTime) NextDayOpen(moment time.Time) (time.Time, bool) {
	return w.NextOpen(period.StartOfDay(w.Zone, w.LocalDate(moment).AddDate(0, 0, 1)))
}

func (w *WorkingTime) WorkingDay(date time.Time) bool {
	return !w.Closed(date) && slices.ContainsFunc(w.Weekly, func(interval Interval) bool { return interval.Weekday == weekdayOf(date) })
}

func (w *WorkingTime) AddWorkingDays(start time.Time, days int) (time.Time, bool) {
	local := start.In(w.Zone)
	date := dateOf(local)
	clock := time.Duration(local.Hour())*time.Hour + time.Duration(local.Minute())*time.Minute + time.Duration(local.Second())*time.Second + time.Duration(local.Nanosecond())
	last := date.AddDate(0, 0, searchedDays)
	for days > 0 {
		if date = date.AddDate(0, 0, 1); date.After(last) {
			return time.Time{}, false
		}
		if w.WorkingDay(date) {
			days--
		}
	}
	return period.Earliest(date.Add(clock), w.Zone)
}
