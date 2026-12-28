package period

import (
	"testing"
	"time"
)

func day(t *testing.T, text string) time.Time {
	t.Helper()
	parsed, err := time.Parse(DayLayout, text)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func TestPresetsFollowTheLocalDay(t *testing.T) {
	zone, _ := time.LoadLocation("America/Sao_Paulo")
	now := time.Date(2026, 3, 1, 1, 30, 0, 0, time.UTC)
	expected := map[Preset][2]string{
		Today: {"2026-02-28", "2026-02-28"}, Yesterday: {"2026-02-27", "2026-02-27"}, Last7Days: {"2026-02-22", "2026-02-28"},
		Last30Days: {"2026-01-30", "2026-02-28"}, Week: {"2026-02-23", "2026-03-01"}, LastWeek: {"2026-02-16", "2026-02-22"},
		Month: {"2026-02-01", "2026-02-28"}, LastMonth: {"2026-01-01", "2026-01-31"}, Quarter: {"2026-01-01", "2026-03-31"},
		LastQuarter: {"2025-10-01", "2025-12-31"}, Year: {"2026-01-01", "2026-12-31"}, LastYear: {"2025-01-01", "2025-12-31"},
	}
	for preset, days := range expected {
		found, err := Selection{Preset: preset}.Resolve(now, zone)
		if err != nil || found.From != day(t, days[0]) || found.To != day(t, days[1]) {
			t.Errorf("%s: %s to %s, %v", preset, found.From.Format(DayLayout), found.To.Format(DayLayout), err)
		}
	}
}

func TestPreviousKeepsWholeMonths(t *testing.T) {
	for _, known := range [][4]string{
		{"2026-03-01", "2026-03-31", "2026-02-01", "2026-02-28"},
		{"2026-01-01", "2026-03-31", "2025-10-01", "2025-12-31"},
		{"2026-03-05", "2026-03-11", "2026-02-26", "2026-03-04"},
	} {
		previous := Between(time.UTC, Custom, day(t, known[0]), day(t, known[1])).Previous()
		if previous.From != day(t, known[2]) || previous.To != day(t, known[3]) {
			t.Errorf("before %s: %s to %s", known[0], previous.From, previous.To)
		}
	}
}

func TestCustomRangeIsChecked(t *testing.T) {
	from, to := day(t, "2026-01-02"), day(t, "2026-01-01")
	late := from.AddDate(0, 0, LongestCustom)
	for _, known := range []struct {
		selection Selection
		expected  error
	}{
		{Selection{Preset: Custom, From: &from}, ErrMissingRange},
		{Selection{Preset: Custom, From: &from, To: &to}, ErrInvertedRange},
		{Selection{Preset: Custom, From: &from, To: &late}, ErrRangeTooLong},
	} {
		if _, err := known.selection.Resolve(time.Now(), time.UTC); err != known.expected {
			t.Errorf("%v instead of %v", err, known.expected)
		}
	}
}

func TestBuckets(t *testing.T) {
	found := ByQuarter.Buckets(day(t, "2025-11-15"), day(t, "2026-04-01"))
	if len(found) != 3 || found[0] != "2025-10-01" || found[2] != "2026-04-01" {
		t.Errorf("quarters: %v", found)
	}
	if found := ByWeek.Buckets(day(t, "2026-03-01"), day(t, "2026-03-02")); len(found) != 2 || found[0] != "2026-02-23" {
		t.Errorf("weeks: %v", found)
	}
}

func TestOffsetsSplitAtDaylightSaving(t *testing.T) {
	zone, _ := time.LoadLocation("America/New_York")
	found := Offsets(zone, day(t, "2026-01-01"), day(t, "2026-12-31"))
	if len(found) != 3 || found[0].Seconds != -18000 || found[1].Seconds != -14400 || found[2].Until != nil {
		t.Fatalf("offsets: %+v", found)
	}
	if expected := time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC); !found[0].Until.Equal(expected) {
		t.Errorf("starts at %s", found[0].Until)
	}
	if found := Offsets(time.UTC, day(t, "2026-01-01"), day(t, "2026-12-31")); len(found) != 1 || found[0].Seconds != 0 {
		t.Errorf("without changes: %+v", found)
	}
}

func TestEarliestFindsTheFirstOfRepeatedHoursAndNoSkippedOne(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	repeated, exists := Earliest(time.Date(2026, 11, 1, 1, 30, 0, 0, time.UTC), zone)
	if !exists || !repeated.Equal(time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)) {
		t.Error(repeated, exists)
	}
	if skipped, exists := Earliest(time.Date(2026, 3, 8, 2, 30, 0, 0, time.UTC), zone); exists {
		t.Error(skipped)
	}
}

func TestAddedMonthsStayInTheMonth(t *testing.T) {
	for _, sample := range []struct {
		from   string
		months int
		to     string
	}{{"2026-01-31", 1, "2026-02-28"}, {"2026-11-30", 3, "2027-02-28"}, {"2028-02-29", 12, "2029-02-28"}, {"2026-03-31", -1, "2026-02-28"}, {"2026-05-10", 0, "2026-05-10"}} {
		if found := AddMonths(day(t, sample.from), sample.months); !found.Equal(day(t, sample.to)) {
			t.Errorf("%s plus %d months: %v", sample.from, sample.months, found)
		}
	}
}
