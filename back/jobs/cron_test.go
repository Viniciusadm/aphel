package jobs

import (
	"testing"
	"time"
)

func TestCronNext(t *testing.T) {
	after := time.Date(2026, 12, 27, 10, 15, 30, 500, time.UTC)
	for expression, want := range map[string]string{
		"*/30 * * * * *":     "2026-12-27T10:16:00Z",
		"0 17 * * * *":       "2026-12-27T10:17:00Z",
		"0 30 9 * * *":       "2026-12-28T09:30:00Z",
		"0 0 8 * * Mon":      "2026-12-28T08:00:00Z",
		"0 0 8 * * 1":        "2027-01-03T08:00:00Z",
		"0 0 0 1 */3 *":      "2027-01-01T00:00:00Z",
		"31 15 10 * * *":     "2026-12-27T10:15:31Z",
		"30 15 10 * * *":     "2026-12-28T10:15:30Z",
		"0 0 0 29 2 *":       "2028-02-29T00:00:00Z",
		"@daily":             "2026-12-28T00:00:00Z",
		"0 0 12 * * * 2030":  "2030-01-01T12:00:00Z",
		"0 0 9-11/2 * * 1-7": "2026-12-27T11:00:00Z",
	} {
		cron, err := ParseCron(expression)
		if err != nil {
			t.Errorf("%s: %v", expression, err)
			continue
		}
		if next, ok := cron.Next(after); !ok || next.Format(time.RFC3339) != want {
			t.Errorf("%s: got %v, want %s", expression, next, want)
		}
	}
	for _, expression := range []string{"", "* * * * *", "60 * * * * *", "0 0 0 * * 0", "a * * * * *", "0 5-1 * * * *"} {
		if _, err := ParseCron(expression); err == nil {
			t.Errorf("%q was accepted", expression)
		}
	}
}
