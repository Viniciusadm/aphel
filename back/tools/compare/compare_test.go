package main

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

const (
	leftID   = "01a2ba4d-f109-735e-af9c-91c7b70c6928"
	rightID  = "01a2ba4d-f10a-7aaa-8bbb-111111111111"
	leftTwo  = "01a2ba4e-0000-735e-af9c-91c7b70c6928"
	rightTwo = "01a2ba4e-0001-7aaa-8bbb-222222222222"
)

func TestGeneratedValuesMayDiffer(t *testing.T) {
	m := NewMatcher()
	for _, texts := range [][2]string{
		{leftID, rightID},
		{"tag " + leftID + " saved", "tag " + rightID + " saved"},
		{"2026-12-28T01:40:13Z", "2026-12-28T01:40:14Z"},
		{"2026-12-28 01:40:13.817881", "2026-12-28 01:40:13.917881"},
		{"1798422013", "1798422014"},
		{"deals-20261229-183559.csv", "deals-20261229-183558.csv"},
		{"lrmTOVZqjI_cJUz-Zm7sIOdNnCMaGfCO", "jVVAm656udaAamogA-ZX1ClhcGxdwlyz"},
		{"aphel_d1ed7762", "aphel_505df24c"},
		{"f_a7836315518e4e9e9f9ad8aedb097391", "f_50454054fae2485889e1654897034315"},
		{"5e59243545290181b4bdbca6b1688eb0e185d7dfc079c9bb6c8072876903d149", "6318e98143999cf723750bc2349323822798afdcba0506df221ca65483782869"},
		{"$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=19$m=19456,t=2,p=1$b3V0cm8$b3V0cm8"},
	} {
		if !m.Text(texts[0], texts[1]) {
			t.Errorf("%q and %q should match", texts[0], texts[1])
		}
	}
}

func TestRealDifferencesAreFound(t *testing.T) {
	m := NewMatcher()
	m.Text(leftID, rightID)
	m.Text(leftTwo, rightTwo)
	for _, texts := range [][2]string{
		{leftID, rightTwo},
		{leftID, leftID},
		{leftID, "x"},
		{"2026-12-28T01:40:13Z", "2026-12-28T01:40:13.000Z"},
		{"2026-12-28T01:40:13Z", "2026-12-27T22:40:13Z"},
		{"1798422013", "1798422013000"},
		{"$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA", "$argon2id$v=19$m=4096,t=2,p=1$c2FsdA$aGFzaA"},
		{"automation_trigger_record_updated_x", "automation_trigger_record_created_x"},
		{"automationTriggerRecordUpdatedAtX", "automationTriggerRecordCreatedAtX"},
		{"#ff0000", "#FF0000"},
	} {
		if m.Text(texts[0], texts[1]) {
			t.Errorf("%q and %q should not match", texts[0], texts[1])
		}
	}
}

func TestBodies(t *testing.T) {
	left := `{"id":"` + leftID + `","n":1,"tags":["a","b"],"gone":null,"by":{"` + leftID + `":1}}`
	for right, expected := range map[string]string{
		`{"id":"` + rightID + `","n":1,"tags":["a","b"],"gone":null,"by":{"` + rightID + `":1}}`:  "",
		`{"id":"` + rightID + `","n":2,"tags":["a","b"],"gone":null,"by":{"` + rightID + `":1}}`:  "body.n",
		`{"id":"` + rightID + `","n":1,"tags":["b","a"],"gone":null,"by":{"` + rightID + `":1}}`:  "body.tags.0 body.tags.1",
		`{"id":"` + rightID + `","n":1,"tags":["a"],"gone":null,"by":{"` + rightID + `":1}}`:      "body.tags.length",
		`{"id":"` + rightID + `","n":1,"tags":["a","b"],"by":{"` + rightID + `":1}}`:              "body.gone",
		`{"id":"` + rightID + `","n":1,"tags":["a","b"],"gone":null,"by":{"` + rightTwo + `":1}}`: "body.by." + leftID + " body.by." + rightTwo,
	} {
		m := NewMatcher()
		m.Text(leftID, rightID)
		if found := paths(compareBodies(m, []byte(left), []byte(right))); found != expected {
			t.Errorf("%s: got %q, want %q", right, found, expected)
		}
	}
}

func TestTables(t *testing.T) {
	left := tagTable([]string{leftID, "a", `{"n":1}`}, []string{leftTwo, "b", `{"n":2}`})
	for name, scenario := range map[string]struct {
		right    *Table
		expected string
	}{
		"same rows in another order": {tagTable([]string{rightID, "b", `{"n":2}`}, []string{rightTwo, "a", `{"n":1}`}), ""},
		"changed column":             {tagTable([]string{rightID, "a", `{"n":1}`}, []string{rightTwo, "c", `{"n":2}`}), "tags[1].name"},
		"changed document":           {tagTable([]string{rightID, "a", `{"n":1}`}, []string{rightTwo, "b", `{"n":3}`}), "tags[1].data.n"},
		"missing row":                {tagTable([]string{rightID, "a", `{"n":1}`}), "tags"},
		"extra row": {tagTable([]string{rightID, "a", `{"n":1}`}, []string{rightTwo, "b", `{"n":2}`},
			[]string{"01a2ba4e-0002-7aaa-8bbb-333333333333", "z", `{"n":9}`}), "tags"},
	} {
		if found := paths(compareTables(NewMatcher(), left, scenario.right)); found != scenario.expected {
			t.Errorf("%s: got %q, want %q", name, found, scenario.expected)
		}
	}
}

func TestEncryptedBytesCompareBySize(t *testing.T) {
	for right, expected := range map[string]string{"\xfe\x01": "", "\xfe\x01\x02": "tags[0].name"} {
		found := paths(compareTables(NewMatcher(), tagTable([]string{leftID, "\xff\x00", "1"}), tagTable([]string{leftID, right, "1"})))
		if found != expected {
			t.Errorf("%q: got %q, want %q", right, found, expected)
		}
	}
}

func TestJobsThatDependOnTimingAreOptional(t *testing.T) {
	columns := []column{{"id", "char", true}, {"kind", "varchar", false}, {"payload", "json", false}, {"finished_at", "datetime", false}}
	for name, scenario := range map[string]struct {
		kind     string
		consumer string
		finished bool
		expected string
	}{
		"finished automation": {"event.consume", "automations.trigger", true, ""},
		"pending automation":  {"event.consume", "automations.trigger", false, "jobs"},
		"another consumer":    {"event.consume", "known.consumer", true, "jobs"},
		"pending dispatch":    {"outbox.dispatch", "", false, ""},
	} {
		values := row{{String: leftID, Valid: true}, {String: scenario.kind, Valid: true},
			{String: `{"consumer":"` + scenario.consumer + `"}`, Valid: true}, {String: "2026-12-28 01:40:13", Valid: scenario.finished}}
		full, empty := &Table{name: "jobs", columns: columns, rows: []row{values}}, &Table{name: "jobs", columns: columns}
		if found := paths(compareTables(NewMatcher(), full, empty)); found != scenario.expected {
			t.Errorf("%s missing: got %q, want %q", name, found, scenario.expected)
		}
		if found := paths(compareTables(NewMatcher(), empty, full)); found != scenario.expected {
			t.Errorf("%s extra: got %q, want %q", name, found, scenario.expected)
		}
	}
}

func TestStatementsAreGroupedByShape(t *testing.T) {
	left := normalize("SELECT * FROM t WHERE id IN ('a', 'b\\'c') AND n = 5 LIMIT 10")
	right := normalize("SELECT *  FROM t WHERE id IN ('z') AND n = 7 LIMIT 20")
	if left != strings.Replace(right, "('z')", "(?)", 1) || strings.Contains(left, "b") {
		t.Fatalf("%q\n%q", left, right)
	}
}

func tagTable(rows ...[]string) *Table {
	table := &Table{name: "tags", columns: []column{{"id", "char", true}, {"name", "varchar", false}, {"data", "json", false}}}
	for _, values := range rows {
		var converted row
		for _, value := range values {
			converted = append(converted, sql.NullString{String: value, Valid: true})
		}
		table.rows = append(table.rows, converted)
	}
	return table
}

func paths(differences []Difference) string {
	var found []string
	for _, difference := range differences {
		found = append(found, difference.Path)
	}
	return strings.Join(found, " ")
}

func TestNumbersWrittenInSinglePrecisionAreTheSame(t *testing.T) {
	for right, expected := range map[string]string{`{"t":0.2}`: "", `{"t":0.21}`: "body.t"} {
		if found := paths(compareBodies(NewMatcher(), []byte(`{"t":0.20000000298023224}`), []byte(right))); found != expected {
			t.Errorf("%s: got %q", right, found)
		}
	}
}

func TestLastPartOfALink(t *testing.T) {
	if token, err := linkParameter("https://app.test/quote/abc-1", ""); err != nil || token != "abc-1" {
		t.Errorf("%q %v", token, err)
	}
}

func TestLimitsStartWithTimeLeftInTheMinute(t *testing.T) {
	early := time.Date(2026, 1, 1, 10, 0, 20, 0, time.UTC)
	late := time.Date(2026, 1, 1, 10, 0, 50, 0, time.UTC)
	cleared, other := Step{SQL: "DELETE FROM rate_limit_counters"}, Step{SQL: "DELETE FROM jobs"}
	for _, wait := range []struct {
		step Step
		now  time.Time
		want time.Duration
	}{{cleared, early, 0}, {cleared, late, 10 * time.Second}, {other, late, 0}} {
		if got := wait.step.untilFreshMinute(wait.now); got != wait.want {
			t.Errorf("%q at %s waits %s, want %s", wait.step.SQL, wait.now, got, wait.want)
		}
	}
}
