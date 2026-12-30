package finance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"aphel/clock"
	"aphel/fault"
	"aphel/portable"
	"aphel/record"
)

func day(written string) clock.Day {
	known, _ := clock.ParseDay(written)
	return known
}

func TestEntriesAreChecked(t *testing.T) {
	cases := []struct {
		values   record.Values
		mode     record.Mode
		accepted bool
	}{
		{record.Values{"amount": "10.5", "company_id": "a"}, record.Creating, true},
		{record.Values{"amount": 3.0, "counterparty": "Energia"}, record.Creating, true},
		{record.Values{"amount": 3.0, "counterparty": "  "}, record.Creating, false},
		{record.Values{"amount": "0", "company_id": "a"}, record.Creating, false},
		{record.Values{"amount": -1.0}, record.Updating, false},
		{record.Values{"amount": 1.0}, record.Updating, true},
	}
	for _, one := range cases {
		draft := &record.Draft{Mode: one.mode, Values: one.values}
		err := checkEntry(context.Background(), nil, draft)
		if (err == nil) != one.accepted || err != nil && !fault.Is(err, "finance_invalid_entry") {
			t.Errorf("%v: %v", one.values, err)
		}
		if one.accepted && one.mode == record.Creating && draft.Values["status"] != open {
			t.Errorf("%v: no status", one.values)
		}
	}
}

func TestUsualValuesFillWhatIsMissing(t *testing.T) {
	draft := &record.Draft{Entity: plans(), Values: record.Values{"default_day": 3.0, "is_active": false}}
	if err := fillUsual(context.Background(), nil, draft); err != nil || draft.Values["default_day"] != 3.0 || draft.Values["days_ahead"] != 10.0 || draft.Values["is_active"] != false {
		t.Fatalf("%v %v", draft.Values, err)
	}
}

func TestStandingFollowsPayments(t *testing.T) {
	cases := []struct {
		sum, due, status string
		overdue          bool
	}{
		{"0", "2026-01-09", open, true}, {"0", "2026-01-10", open, false}, {"0.10", "2026-01-09", partial, true}, {"0.30", "2026-01-01", paid, false},
	}
	for _, one := range cases {
		known := &entry{Amount: decimal.RequireFromString("0.3"), DueOn: day(one.due)}
		if late := known.standsAt(decimal.RequireFromString(one.sum), day("2026-01-10")); late != one.overdue || known.Status != one.status {
			t.Errorf("%+v: %v %s", one, late, known.Status)
		}
	}
	short := &entry{Amount: decimal.RequireFromString("0.3"), Paid: decimal.RequireFromString("0.2"), Status: partial}
	if short.accepts(decimal.RequireFromString("0.1")) != nil || short.accepts(decimal.RequireFromString("0.11")) == nil {
		t.Fatal("the balance is not respected")
	}
	if short.Status = paid; !fault.Is(short.accepts(decimal.RequireFromString("0.1")), codeEntryClosed) {
		t.Fatal("a paid entry accepts payments")
	}
}

func TestRecurringBills(t *testing.T) {
	field := "dia"
	one := &plan{AmountField: "valor", DayField: &field, DefaultDay: 31, DaysAhead: 40}
	due := func(values record.Values, today string) string {
		var days []string
		for _, known := range one.bills(values, day(today)) {
			days = append(days, known.month.String()+" "+known.due.String())
		}
		return strings.Join(days, ", ")
	}
	cases := map[string]struct {
		values record.Values
		today  string
	}{
		"2027-01-01 2027-01-31, 2027-02-01 2027-02-28": {record.Values{"valor": "1200,5"}, "2027-01-20"},
		"2027-01-01 2027-01-05":                        {record.Values{"valor": 10.0, "dia": 5.0}, "2026-12-28"},
		"2026-12-01 2026-12-28, 2027-01-01 2027-01-28": {record.Values{"valor": 10.0, "dia": "28"}, "2026-12-28"},
		"": {record.Values{"valor": 0.0, "dia": 28.0}, "2026-12-28"},
	}
	for expected, given := range cases {
		if got := due(given.values, given.today); got != expected {
			t.Errorf("%v: %q", given, got)
		}
	}
}

func TestChargesAreRead(t *testing.T) {
	made, err := chargeFrom([]byte(`{"reference":"r1","url":"http://x","code":"000"}`))
	if err != nil || made.Reference != "r1" || made.URL != nil || *made.Code != "000" {
		t.Fatalf("%+v %v", made, err)
	}
	for _, answer := range []string{`[]`, `{}`, `{"reference":5}`, `{"error":{"message":"sem saldo"}}`, `{"reference":"` + strings.Repeat("x", longestReference+1) + `"}`} {
		if _, err := chargeFrom([]byte(answer)); !fault.Is(err, codeProviderFailed) {
			t.Errorf("%s: %v", answer, err)
		}
	}
	received := reportedCharge{"event_id": strings.Repeat("é", longestExternal+2), "method": "zz", "paid_on": "2026-01-02T10:00:00Z"}.receipt("bank", "r1", 5)
	if len([]rune(*received.externalID)) != longestExternal || received.method != otherMethod || received.paidOn.String() != "2026-01-02" {
		t.Fatalf("%+v", received)
	}
}

func TestMonths(t *testing.T) {
	shown := byMonth([]monthTotals{{"2026-01", "in", 10, 4, 6}, {"2026-01", "out", 3, 0, 0}, {"2026-02", "out", 1, 1, 0}})
	if len(shown) != 2 || shown[0].Receivable != 10 || shown[0].Payable != 3 || shown[1].Paid != 1 {
		t.Fatalf("%+v", shown)
	}
	usual := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	for written, expected := range map[string]string{"2027-03-15": "2027-03", "2027-13": "2026-01", "x": "2026-01"} {
		if got := monthOf(&written, usual).Format("2006-01"); got != expected {
			t.Errorf("%s: %s", written, got)
		}
	}
}

func TestPackagedPlansAreChecked(t *testing.T) {
	var issues portable.Issues
	entries := []packagePlan{{Name: "a", AmountField: "f", DefaultDay: 1}, {Name: "a", AmountField: " ", DefaultDay: 32, DaysAhead: farthest + 1}, {Name: " ", AmountField: "f", DefaultDay: 1}}
	if err := checkPlans(context.Background(), nil, entries, &issues); err != nil {
		t.Fatal(err)
	}
	codes := make([]string, len(issues))
	for index := range issues {
		codes[index] = issues[index].Path + ":" + issues[index].Code
	}
	if got := strings.Join(codes, " "); got != "1.name:duplicated_plan 1.amount_field:invalid_field 1.default_day:invalid_day 1.days_ahead:invalid_days 2.name:invalid_name" {
		t.Fatal(got)
	}
}
