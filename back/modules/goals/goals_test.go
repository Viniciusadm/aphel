package goals

import (
	"testing"

	"aphel/clock"
	"aphel/fault"

	"github.com/shopspring/decimal"
)

func on(t *testing.T, text string) clock.Day {
	t.Helper()
	day, ok := clock.ParseDay(text)
	if !ok {
		t.Fatalf("%q is not a day", text)
	}
	return day
}

func TestPeriodsCoverWholeCalendarUnits(t *testing.T) {
	for _, known := range []struct {
		period               Period
		day, starts, expires string
	}{
		{"month", "2028-02-15", "2028-02-01", "2028-02-29"},
		{"quarter", "2026-11-30", "2026-10-01", "2026-12-31"},
		{"year", "2026-01-01", "2026-01-01", "2026-12-31"},
	} {
		starts, ends := known.period.bounds(on(t, known.day))
		if starts.String() != known.starts || ends.String() != known.expires {
			t.Errorf("%s of %s: %s to %s", known.period, known.day, starts, ends)
		}
	}
}

func TestProgressFollowsTheElapsedShare(t *testing.T) {
	row := &goal{Metric: wonAmount, StartsOn: on(t, "2026-04-01"), EndsOn: on(t, "2026-04-30"), Target: "1000.00"}
	for _, known := range []struct {
		day      string
		actual   int64
		status   Status
		expected float64
	}{
		{"2026-03-31", 0, upcoming, 0}, {"2026-04-15", 500, onTrack, 0.5}, {"2026-04-15", 499, behind, 0.5},
		{"2026-04-01", 1000, achieved, 0.0333}, {"2026-05-01", 999, missed, 1},
	} {
		found := row.progress(decimal.NewFromInt(known.actual), on(t, known.day).Time)
		if found.Status != known.status || found.Expected != known.expected {
			t.Errorf("%s with %d: %+v", known.day, known.actual, found)
		}
	}
}

func TestTargets(t *testing.T) {
	for _, known := range []struct {
		written any
		metric  Metric
		target  string
		refused bool
	}{
		{" 10.5 ", wonAmount, "10.50", false}, {int64(3), wonCount, "3.00", false}, {"3.5", wonCount, "", true}, {"1.234", wonAmount, "", true},
		{"0", wonAmount, "", true}, {nil, wonAmount, "", true}, {"10000000000000000", wonAmount, "", true}, {largestTarget, wonAmount, largestTarget, false},
	} {
		var problems fault.Problems
		target := readTarget(known.written, known.metric, &problems)
		if known.refused != (len(problems) == 1) || !known.refused && target != known.target {
			t.Errorf("%v of %s: %q, %v", known.written, known.metric, target, problems)
		}
	}
}

func TestAuthorityReachesOwners(t *testing.T) {
	mine, theirs, team := &goal{OwnerType: ofUser, UserID: new("ana")}, &goal{OwnerType: ofUser, UserID: new("bia")}, &goal{OwnerType: ofTeam, TeamID: new("sales")}
	whole := &goal{OwnerType: ofOrganization}
	own := &authority{users: []string{"ana"}, actor: "ana", seenTeams: []string{"sales"}}
	reader := &authority{actor: "ana", seenTeams: []string{"sales"}}
	leader := &authority{users: []string{"bia", "ana"}, teams: []string{"sales"}, actor: "ana", seenTeams: []string{"sales"}}
	for _, known := range []struct {
		who             *authority
		row             *goal
		sees, mayManage bool
	}{
		{own, mine, true, true}, {own, theirs, false, false}, {own, team, true, false}, {own, whole, true, false},
		{reader, mine, true, false}, {reader, team, true, false}, {leader, theirs, true, true}, {leader, team, true, true}, {leader, whole, true, false},
		{&authority{all: true}, whole, true, true},
	} {
		if known.who.sees(known.row) != known.sees || known.who.allows(known.row) != known.mayManage {
			t.Errorf("%+v of %+v: sees %v, manages %v", known.who, known.row, known.who.sees(known.row), known.who.allows(known.row))
		}
	}
}

func TestElapsedCountsTheCurrentDay(t *testing.T) {
	row := &goal{StartsOn: on(t, "2026-01-01"), EndsOn: on(t, "2026-01-10")}
	if share := row.elapsed(on(t, "2026-01-05").Time); share != 0.5 {
		t.Errorf("elapsed %v", share)
	}
}
