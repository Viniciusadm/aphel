package tasks

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/fault"
	"aphel/payload"
	"aphel/period"
)

type frequency string

const (
	daily   frequency = "daily"
	weekly  frequency = "weekly"
	monthly frequency = "monthly"
	yearly  frequency = "yearly"

	mostPeriods       = 365
	mostOccurrences   = 1000
	mostPeriodsWalked = 4000
	hoursOfGap        = 4
)

func (frequency) Choices() []string {
	return []string{string(daily), string(weekly), string(monthly), string(yearly)}
}

type weekday string

var weekdays = []string{"mo", "tu", "we", "th", "fr", "sa", "su"}

func (weekday) Choices() []string { return weekdays }

func (w weekday) order() int { return slices.Index(weekdays, string(w)) }

func orderOf(day time.Time) int { return (int(day.Weekday()) + 6) % 7 }

type ruleRequest struct {
	_         payload.Strict
	Frequency frequency `json:"frequency"`
	Interval  *int64    `json:"interval"`
	ByWeekday []weekday `json:"by_weekday,default"`
	MonthDay  *int64    `json:"month_day"`
	Until     *string   `json:"until"`
	Count     *int64    `json:"count"`
}

type rule struct {
	frequency frequency
	interval  int
	weekdays  []weekday
	monthDay  *int
	until     *time.Time
	count     *int
}

func between(value *int64, least, most int64, field string, problems *fault.Problems) *int {
	if value == nil {
		return nil
	}
	if *value < least || *value > most {
		problems.Check("recurrence."+field, fmt.Sprintf("must be an integer between %d and %d", least, most))
		return nil
	}
	number := int(*value)
	return &number
}

func (r *ruleRequest) rule(anchor time.Time, problems *fault.Problems) *rule {
	refuse := func(field, problem string) { problems.Check("recurrence."+field, problem) }
	known := len(*problems)
	built := &rule{frequency: r.Frequency, interval: 1}
	if present(r.Until) {
		until, err := time.Parse(period.DayLayout, strings.TrimSpace(*r.Until))
		if err != nil {
			refuse("until", "must be a date such as 2026-12-31")
			return nil
		}
		built.until = &until
	}
	if interval := between(r.Interval, 1, mostPeriods, "interval", problems); interval != nil {
		built.interval = *interval
	}
	switch {
	case r.Frequency == weekly:
		built.weekdays = slices.Clone(r.ByWeekday)
		if len(built.weekdays) == 0 {
			built.weekdays = []weekday{weekday(weekdays[orderOf(anchor)])}
		}
		slices.SortFunc(built.weekdays, func(left, right weekday) int { return left.order() - right.order() })
		built.weekdays = slices.Compact(built.weekdays)
	case len(r.ByWeekday) > 0:
		refuse("by_weekday", "is only allowed for weekly recurrences")
	}
	switch {
	case r.Frequency != monthly && r.MonthDay != nil:
		refuse("month_day", "is only allowed for monthly recurrences")
	case r.Frequency == monthly && r.MonthDay == nil:
		day := anchor.Day()
		built.monthDay = &day
	case r.Frequency == monthly:
		built.monthDay = between(r.MonthDay, 1, 31, "month_day", problems)
	}
	built.count = between(r.Count, 1, mostOccurrences, "count", problems)
	if built.until != nil && r.Count != nil {
		refuse("until", "must not be sent together with count")
	}
	if built.until != nil && built.until.Before(dayOf(anchor)) {
		refuse("until", "must not be before the due date")
	}
	if len(*problems) > known {
		return nil
	}
	return built
}

func dayOf(moment time.Time) time.Time { return moment.Truncate(24 * time.Hour) }

func (r *rule) String() string {
	parts := []string{"FREQ=" + strings.ToUpper(string(r.frequency)), "INTERVAL=" + strconv.Itoa(r.interval)}
	if len(r.weekdays) > 0 {
		parts = append(parts, "BYDAY="+strings.ToUpper(strings.Join(namesOf(r.weekdays), ",")))
	}
	if r.monthDay != nil {
		parts = append(parts, "BYMONTHDAY="+strconv.Itoa(*r.monthDay))
	}
	if r.until != nil {
		parts = append(parts, "UNTIL="+r.until.Format("20060102"))
	}
	if r.count != nil {
		parts = append(parts, "COUNT="+strconv.Itoa(*r.count))
	}
	return strings.Join(parts, ";")
}

func namesOf(days []weekday) []string {
	names := make([]string, len(days))
	for index, day := range days {
		names[index] = string(day)
	}
	return names
}

func (r *rule) ended(slot time.Time) bool { return r.until != nil && dayOf(slot).After(*r.until) }

func (r *rule) next(anchor, after, earliest time.Time) *time.Time {
	threshold := after
	if earliest.After(after) {
		threshold = earliest
	}
	start := max(r.periodsUntil(anchor, threshold)-1, 0)
	for step := start; step < start+mostPeriodsWalked; step++ {
		slots := r.slots(anchor, step*r.interval)
		for _, slot := range slots {
			if slot.Before(anchor) || !slot.After(after) || slot.Before(earliest) {
				continue
			}
			if r.ended(slot) {
				return nil
			}
			return &slot
		}
		if len(slots) > 0 && r.ended(slots[0]) {
			return nil
		}
	}
	return nil
}

func (r *rule) periodsUntil(anchor, threshold time.Time) int {
	days := int(dayOf(threshold).Sub(dayOf(anchor)) / (24 * time.Hour))
	if days <= 0 {
		return 0
	}
	switch r.frequency {
	case daily:
		return days / r.interval
	case weekly:
		return days / (7 * r.interval)
	case monthly:
		return ((threshold.Year()-anchor.Year())*12 + int(threshold.Month()) - int(anchor.Month())) / r.interval
	}
	return (threshold.Year() - anchor.Year()) / r.interval
}

func (r *rule) slots(anchor time.Time, step int) []time.Time {
	switch r.frequency {
	case daily:
		return []time.Time{anchor.AddDate(0, 0, step)}
	case weekly:
		monday := anchor.AddDate(0, 0, 7*step-orderOf(anchor))
		slots := make([]time.Time, len(r.weekdays))
		for index, day := range r.weekdays {
			slots[index] = monday.AddDate(0, 0, day.order())
		}
		return slots
	case monthly:
		day := anchor.Day()
		if r.monthDay != nil {
			day = *r.monthDay
		}
		return []time.Time{inMonth(anchor, 0, step, day)}
	}
	return []time.Time{inMonth(anchor, step, 0, anchor.Day())}
}

func inMonth(anchor time.Time, years, months, day int) time.Time {
	first := time.Date(anchor.Year()+years, anchor.Month()+time.Month(months), 1, anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(day, last)-1)
}

func wall(zone *time.Location, moment time.Time) time.Time {
	local := moment.In(zone)
	return time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
}

func instantOf(zone *time.Location, local time.Time) time.Time {
	for hours := range hoursOfGap {
		if found, exists := period.Earliest(local.Add(time.Duration(hours)*time.Hour), zone); exists {
			return found.UTC()
		}
	}
	return local
}

type occurrence struct {
	seriesID string
	index    int
}

type series struct {
	id       string
	rule     *rule
	anchor   time.Time
	template template
	endedAt  *time.Time
}

func (s *series) active() bool { return s != nil && s.endedAt == nil }

func (s *series) text() any {
	if !s.active() {
		return nil
	}
	return s.rule.String()
}

func (s *series) nextDue(zone *time.Location, due time.Time, index int, now time.Time) *time.Time {
	if !s.active() || s.rule.count != nil && index > *s.rule.count {
		return nil
	}
	slot := s.rule.next(s.anchor, wall(zone, due), dayOf(wall(zone, now)))
	if slot == nil {
		return nil
	}
	found := instantOf(zone, *slot)
	return &found
}
