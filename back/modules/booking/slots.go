package booking

import (
	"slices"
	"time"

	"aphel/clock"
	"aphel/worktime"
)

type slot struct {
	StartsAt clock.Moment `json:"starts_at"`
	EndsAt   clock.Moment `json:"ends_at"`
}

type opening struct {
	*agenda
	busy     []worktime.Span
	booked   []worktime.Span
	length   time.Duration
	step     time.Duration
	earliest time.Time
	latest   time.Time
}

func minutes(count uint32) time.Duration { return time.Duration(count) * time.Minute }

func (o *opening) taken(from, to time.Time) bool {
	from, to = from.Add(-minutes(o.before)), to.Add(minutes(o.after))
	overlaps := func(span worktime.Span) bool { return from.Before(span.To) && to.After(span.From) }
	return slices.ContainsFunc(o.busy, overlaps) || slices.ContainsFunc(o.booked, overlaps)
}

func (o *opening) slots(from, to, now time.Time) []slot {
	o.earliest, o.latest = now.Add(minutes(o.notice)), now.AddDate(0, 0, int(o.horizon))
	if from.After(o.earliest) {
		o.earliest = from
	}
	if to.Before(o.latest) {
		o.latest = to
	}
	if o.length <= 0 || o.step <= 0 || !o.earliest.Before(o.latest) {
		return nil
	}
	hours := worktime.New(o.zone, o.weekly)
	perDay := map[time.Time]uint32{}
	for _, span := range o.booked {
		perDay[hours.LocalDate(span.From)]++
	}
	var free []slot
	last := hours.LocalDate(o.latest).AddDate(0, 0, 1)
	for day := hours.LocalDate(o.earliest).AddDate(0, 0, -1); !day.After(last); day = day.AddDate(0, 0, 1) {
		if o.perDay == nil || perDay[day] < *o.perDay {
			free = append(free, o.within(hours, day)...)
		}
	}
	return merged(free)
}

func (o *opening) within(hours *worktime.WorkingTime, day time.Time) (free []slot) {
	for _, span := range hours.Day(day) {
		for start := span.From; !start.Add(o.length).After(span.To); start = start.Add(o.step) {
			end := start.Add(o.length)
			if !start.Before(o.earliest) && start.Before(o.latest) && hours.LocalDate(start).Equal(day) && !o.taken(start, end) {
				free = append(free, slot{clock.Moment{Time: start.UTC()}, clock.Moment{Time: end.UTC()}})
			}
		}
	}
	return free
}

func merged(free []slot) []slot {
	slices.SortFunc(free, func(left, right slot) int { return left.StartsAt.Compare(right.StartsAt.Time) })
	return slices.CompactFunc(free, func(left, right slot) bool { return left.StartsAt.Equal(right.StartsAt.Time) })
}
