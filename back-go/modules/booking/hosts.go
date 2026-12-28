package booking

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/assignment"
	"aphel/contracts/calendar"
	"aphel/contracts/tasks"
	"aphel/fault"
	"aphel/module"
	"aphel/tenant"
	"aphel/worktime"
)

const (
	aroundDays = 24 * time.Hour
	mostWindow = 42 * 24 * time.Hour
)

type window struct{ from, to time.Time }

func (w window) check() error {
	if !w.to.After(w.from) || w.to.Sub(w.from) > mostWindow {
		return fault.Field("invalid window", "to", "must be after from and at most 42 days later")
	}
	return nil
}

func resolve(ctx context.Context, written string) (*meetingType, error) {
	slug := strings.ToLower(strings.TrimSpace(written))
	if slug == "" || len(slug) > longestSlug {
		return nil, typeNotFound()
	}
	found, err := findType(ctx, "slug", slug, everyone())
	if err == nil && (found == nil || !found.Active) {
		return nil, typeNotFound()
	}
	return found, err
}

func scopeOf(ctx context.Context, user string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return app.LoadScope(ctx, user)
}

func acting(ctx context.Context, user string, teams []string) context.Context {
	scope := access.NewFullScope(user, access.SystemRole)
	scope.TeamIDs = teams
	return access.With(ctx, scope)
}

func hosting(ctx context.Context, ids []string) ([]*host, error) {
	var allowed []string
	teams := map[string][]string{}
	for _, id := range ids {
		scope, err := scopeOf(ctx, id)
		if err != nil {
			return nil, err
		}
		if scope != nil && scope.Has(canManage) {
			allowed, teams[id] = append(allowed, id), scope.TeamIDs
		}
	}
	found, err := findHosts(ctx, allowed, everyone())
	if err != nil {
		return nil, err
	}
	hosts := make([]*host, 0, len(allowed))
	for _, id := range allowed {
		if known := found[id]; known != nil {
			known.teams = teams[id]
			hosts = append(hosts, known)
		}
	}
	return hosts, nil
}

func (t *meetingType) hosts(ctx context.Context) ([]*host, error) {
	if t.RuleID == nil {
		return hosting(ctx, []string{t.OwnerID})
	}
	source, enabled, err := module.Provider[assignment.Hosts](ctx)
	if err != nil || !enabled {
		return nil, err
	}
	pool, err := source.Pool(ctx, *t.RuleID, clock.Now())
	if err != nil || pool.Rule == nil {
		return nil, err
	}
	ids, weights := make([]string, len(pool.Members)), map[string]int{}
	for index, member := range pool.Members {
		ids[index], weights[member.UserID] = member.UserID, member.Weight
	}
	hosts, err := hosting(ctx, ids)
	for _, known := range hosts {
		known.weight = weights[known.id]
		for _, member := range pool.Rule.Members {
			if member.UserID == known.id && member.Away {
				known.away = append(known.away, awayPeriod{member.AwayFrom, member.AwayUntil})
			}
		}
	}
	return hosts, err
}

func busy(ctx context.Context, user string, from, to time.Time, except string) (spans []worktime.Span, known bool, err error) {
	meetings, err := tasks.FindMeetings(ctx)
	if err != nil {
		return nil, false, err
	}
	if spans, err = meetings.Busy(ctx, user, from, to, except); err != nil {
		return nil, false, err
	}
	calendars, err := module.Extensions[*calendar.Availability](ctx)
	if err != nil {
		return nil, false, err
	}
	for _, source := range calendars {
		taken, _, err := source.Busy(ctx, user, from, to)
		if err != nil {
			slog.WarnContext(ctx, "external calendar unavailable; hiding the host's slots", "calendar", source.Key, "error", err)
			return nil, false, nil
		}
		spans = append(spans, taken...)
	}
	return spans, true, nil
}

func (t *meetingType) opening(known *host, busy, booked []worktime.Span) *opening {
	return &opening{agenda: &known.agenda, busy: busy, booked: booked, length: minutes(t.Duration), step: minutes(t.Interval)}
}

func (t *meetingType) free(ctx context.Context, hosts []*host, wanted window, moving *booking) ([][]slot, error) {
	db, err := tenant.DB(ctx)
	if err != nil {
		return nil, err
	}
	from, to, except, task := wanted.from.Add(-aroundDays), wanted.to.Add(aroundDays), "", ""
	if moving != nil {
		except = moving.ID
		if moving.ActivityID != nil {
			task = *moving.ActivityID
		}
	}
	ids := make([]string, len(hosts))
	for index, known := range hosts {
		ids[index] = known.id
	}
	booked, err := bookedBy(ctx, db, ids, from, to, except, "")
	if err != nil {
		return nil, err
	}
	free := make([][]slot, len(hosts))
	for index, known := range hosts {
		spans, reached, err := busy(ctx, known.id, from, to, task)
		if err != nil {
			return nil, err
		}
		if !reached {
			continue
		}
		for _, found := range t.opening(known, spans, booked[known.id]).slots(wanted.from, wanted.to, clock.Now()) {
			if !known.awayAt(found.StartsAt.Time) {
				free[index] = append(free[index], found)
			}
		}
	}
	return free, nil
}

func (t *meetingType) freeAt(ctx context.Context, hosts []*host, at time.Time, moving *booking) (available []*host, err error) {
	free, err := t.free(ctx, hosts, window{at, at.Add(time.Minute)}, moving)
	for index, known := range hosts {
		if err == nil && startsWith(free[index], at) {
			available = append(available, known)
		}
	}
	return available, err
}

func startsWith(free []slot, at time.Time) bool { return len(free) > 0 && free[0].StartsAt.Equal(at) }
