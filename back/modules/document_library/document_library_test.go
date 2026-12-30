package document_library

import (
	"testing"
	"time"

	"aphel/clock"
	"aphel/modules/document_library/reading"
)

func dayOf(year int, month time.Month, day int) *clock.Day {
	return &clock.Day{Time: time.Date(year, month, day, 0, 0, 0, 0, time.UTC)}
}

func TestSituationFollowsTheDaysLeft(t *testing.T) {
	today := *dayOf(2026, 3, 1)
	for expected, kept := range map[string]*document{
		missing: nil, inOrder: {Status: statusValid}, expired: {Status: statusValid, ExpiresOn: dayOf(2026, 2, 28)}, dueSoon: {Status: statusValid, ExpiresOn: dayOf(2026, 3, 6)},
		dueLater: {Status: statusValid, ExpiresOn: dayOf(2026, 3, 16)}, expiring: {Status: statusValid, ExpiresOn: dayOf(2026, 3, 31)},
	} {
		if found := situation(today, 30, kept); found != expected {
			t.Errorf("%s: %s", expected, found)
		}
	}
	if found := situation(today, 30, &document{Status: statusExpired}); found != expired {
		t.Error(found)
	}
}

func TestTheBestDocumentIsLiveAndLastsLonger(t *testing.T) {
	past, short, long, forever := &document{Status: statusExpired}, &document{Status: statusValid, ExpiresOn: dayOf(2026, 3, 1)}, &document{Status: statusValid, ExpiresOn: dayOf(2026, 4, 1)}, &document{Status: statusValid}
	ordered := []*document{past, short, long, forever}
	for index := 1; index < len(ordered); index++ {
		if !better(ordered[index], ordered[index-1]) || better(ordered[index-1], ordered[index]) {
			t.Errorf("position %d", index)
		}
	}
}

func TestMonthsAreReadInBothOrders(t *testing.T) {
	for written, expected := range map[string]string{"2026-03": "2026-03", "3/2026": "2026-03", " 12 / 2026 ": "2026-12", "2026-13": "", "2026": "", "a/2026": "", "3/26": ""} {
		if month, valid := monthOf(written); month != expected || valid != (expected != "") {
			t.Errorf("%q: %q %v", written, month, valid)
		}
	}
}

func TestCodesAreLookedUpWithAndWithoutZeros(t *testing.T) {
	for value, expected := range map[string][]any{"A7": {"A7"}, "42": {"42", "000042"}, "0042": {"0042", "42", "000042"}, "0": {"0", "000000"}} {
		found := codesLike(value)
		if len(found) != len(expected) {
			t.Errorf("%s: %v", value, found)
			continue
		}
		for index := range found {
			if found[index] != expected[index] {
				t.Errorf("%s: %v", value, found)
			}
		}
	}
}

func TestTheLatestOfEachKindIsFound(t *testing.T) {
	kinds := []reading.Kind{{ID: "a", Key: "das", Name: "DAS"}}
	kept := func() []document {
		return []document{
			{ID: "1", KindID: "a", Status: statusValid, Period: dayOf(2026, 1, 1)},
			{ID: "2", KindID: "a", Status: statusValid, Period: dayOf(2026, 2, 1), ExpiresOn: dayOf(2026, 2, 20)},
			{ID: "3", KindID: "b", Status: statusExpired},
		}
	}
	found := latestOf(kept(), kinds, "", *dayOf(2026, 3, 1))
	if len(found) != 2 || found[0].ID != "2" || found[0].Valid || *found[0].Kind != "das" || len(found[0].Periods) != 2 || found[1].Kind != nil {
		t.Fatalf("%+v", found)
	}
	found = latestOf(kept(), kinds, "2026-01", *dayOf(2026, 3, 1))
	if len(found) != 1 || found[0].ID != "1" || !found[0].Valid {
		t.Fatalf("%+v", found)
	}
}

func TestOlderAndRepeatedDocumentsWaitForAPerson(t *testing.T) {
	kind, slot := &reading.Kind{Name: "CND"}, []document{{ID: "1", IssuedOn: dayOf(2026, 3, 5)}}
	received := &incoming{}
	for issued, expected := range map[*clock.Day]string{dayOf(2026, 3, 1): reasonOlder, dayOf(2026, 3, 5): reasonSameDate, dayOf(2026, 3, 6): "", nil: ""} {
		found := received.doubts(kind, slot, issued)
		if (found == nil) != (expected == "") || found != nil && found.reason != expected {
			t.Errorf("%v: %+v", issued, found)
		}
	}
}

func TestAnEmptyExtractionIsNoChange(t *testing.T) {
	written := reading.Written{Key: "invoice", Name: "Invoice", Group: "Tax", Extraction: &reading.Extraction{}, Rules: []reading.Rule{}}
	step, err := kindStep([]reading.Kind{*written.Kind("1")}, &written)
	if err != nil || len(step.Item.Changes) != 0 {
		t.Errorf("an unchanged document type was changed: %v %v", step.Item.Changes, err)
	}
}
