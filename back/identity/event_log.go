package identity

import (
	"net/http"
	"slices"
	"strings"

	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
)

type eventQuery struct {
	Kind *string `query:"kind"`
	From *string `query:"from"`
	To   *string `query:"to"`
}

type eventUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type loggedEvent struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	User       *eventUser     `json:"user"`
	IP         *string        `json:"ip"`
	Device     deviceAnswer   `json:"device"`
	Agent      *string        `json:"user_agent"`
	Metadata   map[string]any `json:"metadata"`
	OccurredAt clock.Moment   `json:"occurred_at"`
}

type eventFilter struct {
	userID *string
	kinds  []string
	period httpapi.Period
}

func answerEvents(w http.ResponseWriter, r *http.Request, owner func() (*string, error)) error {
	page, err := httpapi.Pagination(r)
	if err != nil {
		return err
	}
	query, err := httpapi.Query[eventQuery](r)
	if err != nil {
		return err
	}
	userID, err := owner()
	if err != nil {
		return err
	}
	filter, err := query.filter(userID)
	if err != nil {
		return err
	}
	found, total, err := listEvents(r.Context(), filter, page)
	if err != nil {
		return err
	}
	return httpapi.AnswerPage(w, page, total, found)
}

func (q eventQuery) filter(userID *string) (eventFilter, error) {
	var problems fault.Problems
	filter := eventFilter{userID: userID}
	for kind := range strings.SplitSeq(httpapi.Trimmed(q.Kind), ",") {
		switch kind = strings.TrimSpace(kind); {
		case kind == "" || slices.Contains(filter.kinds, kind):
		case slices.Contains(securityKinds, kind):
			filter.kinds = append(filter.kinds, kind)
		default:
			problems.Check("kind", "unknown security event kind: "+kind)
		}
	}
	filter.period = httpapi.ParsePeriod(q.From, q.To, "must be an ISO-8601 date-time with time zone", &problems)
	return filter, problems.Failure("invalid security event filters")
}
