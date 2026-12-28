package people

import (
	"testing"

	"aphel/clock"
	"aphel/record"
)

func TestNamePartsSplitsOnlyWhenNoFirstNameWasWritten(t *testing.T) {
	for _, known := range []struct {
		body        record.Values
		first, last any
	}{
		{record.Values{"name": "Eva Maria Dias"}, "Eva", "Maria Dias"},
		{record.Values{"name": "  Uno  "}, "Uno", nil},
		{record.Values{"name": "Ivo Reis", "last_name": "Dias"}, "Ivo Reis", "Dias"},
		{record.Values{"name": "Ignorado", "first_name": "Ana"}, "Ana", nil},
		{record.Values{"name": 3}, nil, nil},
	} {
		nameParts(known.body)
		if known.body[firstField] != known.first || known.body[lastField] != known.last {
			t.Errorf("got %v, wanted %v %v", known.body, known.first, known.last)
		}
		if _, kept := known.body[nameField]; kept {
			t.Errorf("the full name was kept in %v", known.body)
		}
	}
}

func TestFullNameIgnoresMissingParts(t *testing.T) {
	for wanted, values := range map[string]record.Values{
		"Ana Souza": {firstField: " Ana ", lastField: " Souza "},
		"Ana":       {firstField: "Ana", lastField: nil},
		"":          {},
	} {
		if got := fullName(values); got != wanted {
			t.Errorf("got %q, wanted %q", got, wanted)
		}
	}
}

func TestUpcomingStartsTodayAndStopsWhenFull(t *testing.T) {
	dates := []birthDate{}
	for _, written := range []string{"1990-12-03", "1985-12-28", "2001-12-30", "1970-12-28"} {
		day, _ := clock.ParseDay(written)
		dates = append(dates, birthDate{day, 2})
	}
	ordered := upcoming(dates, 28, 50)
	for index, wanted := range []string{"1970-12-28", "1985-12-28", "2001-12-30", "1990-12-03"} {
		if ordered[index].day.String() != wanted {
			t.Errorf("place %d is %s, wanted %s", index, ordered[index].day, wanted)
		}
	}
	if limited := upcoming(dates, 28, 3); len(limited) != 2 {
		t.Errorf("got %d dates, wanted 2", len(limited))
	}
}

func TestBirthOfReadsCustomValues(t *testing.T) {
	day, dated := birthOf(record.Values{"custom_fields": record.Values{birthday: "1990-12-28"}})
	if !dated || day.Day() != 28 {
		t.Errorf("got %v %v", day, dated)
	}
	if _, dated := birthOf(record.Values{}); dated {
		t.Error("a person without a birthday was dated")
	}
}
