package query

import (
	"context"
	"sync"
	"time"
	_ "time/tzdata"

	"aphel/clock"
	"aphel/database"
	"aphel/field"
	"aphel/period"
	"aphel/tenant"
)

const zoneLifetime = 5 * time.Second

type zoneCache struct {
	sync.Mutex
	zone   *time.Location
	loaded time.Time
}

func (c *zoneCache) usable() bool {
	return c.zone != nil && time.Since(c.loaded) < zoneLifetime
}

var zones = tenant.NewLocal(func() *zoneCache { return &zoneCache{} })

func Zone(ctx context.Context) (*time.Location, error) {
	known, err := tenant.Hold(ctx, zones, (*zoneCache).usable)
	if err != nil {
		return nil, err
	}
	defer known.Unlock()
	if known.usable() {
		return known.zone, nil
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	written, err := database.First(ctx, db, database.Value[*string], "SELECT timezone FROM organization_settings WHERE id = 1")
	if err != nil {
		return nil, err
	}
	zone := time.UTC
	if written != nil && *written != nil {
		if found, err := time.LoadLocation(**written); err == nil {
			zone = found
		}
	}
	known.zone, known.loaded = zone, time.Now()
	return zone, nil
}

type calendar struct {
	now  time.Time
	zone *time.Location
}

func calendarNow(ctx context.Context) (calendar, error) {
	zone, err := Zone(ctx)
	return calendar{clock.Now(), zone}, err
}

func (c calendar) today() time.Time { return period.LocalDay(c.now, c.zone) }

func (c calendar) start(day time.Time) time.Time { return period.StartOfDay(c.zone, day) }

func monthsAfter(first time.Time, months int) time.Time { return first.AddDate(0, months, 0) }

func (c calendar) span(operator Operator) (from, until time.Time) {
	today := c.today()
	monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	switch operator {
	case Yesterday:
		return today.AddDate(0, 0, -1), today
	case Tomorrow:
		return today.AddDate(0, 0, 1), today.AddDate(0, 0, 2)
	case ThisWeek:
		return monday, monday.AddDate(0, 0, 7)
	case LastWeek:
		return monday.AddDate(0, 0, -7), monday
	case NextWeek:
		return monday.AddDate(0, 0, 7), monday.AddDate(0, 0, 14)
	case ThisMonth:
		return month, monthsAfter(month, 1)
	case LastMonth:
		return monthsAfter(month, -1), month
	case NextMonth:
		return monthsAfter(month, 1), monthsAfter(month, 2)
	case ThisYear:
		start := time.Date(today.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
		return start, start.AddDate(1, 0, 0)
	}
	return today, today.AddDate(0, 0, 1)
}

func DaysOfPeriod(operator Operator, now time.Time, zone *time.Location) (from, until time.Time, known bool) {
	switch operator {
	case Today, Yesterday, Tomorrow, ThisWeek, LastWeek, NextWeek, ThisMonth, LastMonth, NextMonth, ThisYear:
		from, until = calendar{now, zone}.span(operator)
		return from, until, true
	}
	return from, until, false
}

func (c calendar) bound(kind field.Type, day *time.Time) any {
	if day == nil {
		return nil
	}
	if kind == field.DateTime {
		return c.start(*day)
	}
	return *day
}

func (c calendar) days(kind field.Type, from, until *time.Time) test {
	return within(c.bound(kind, from), c.bound(kind, until))
}

func (c calendar) offset(kind field.Type) int {
	if kind != field.DateTime {
		return 0
	}
	_, seconds := c.now.In(c.zone).Zone()
	return seconds
}
