package httpapi

import (
	"strings"
	"time"

	"aphel/fault"
	"aphel/payload"
)

type Period struct {
	From *time.Time
	To   *time.Time
}

func ParsePeriod(from, to *string, problem string, problems *fault.Problems) Period {
	period := Period{parseLimit("from", from, problem, problems), parseLimit("to", to, problem, problems)}
	if period.From != nil && period.To != nil && period.From.After(*period.To) {
		problems.Check("to", "must not be before from")
	}
	return period
}

func parseLimit(field string, written *string, problem string, problems *fault.Problems) *time.Time {
	text := Trimmed(written)
	if text == "" {
		return nil
	}
	moment, wrong := payload.ParseMoment(text)
	if wrong != "" {
		problems.Check(field, problem)
		return nil
	}
	return &moment
}

func Trimmed(written *string) string {
	if written == nil {
		return ""
	}
	return strings.TrimSpace(*written)
}
