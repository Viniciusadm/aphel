package telephony

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/crm"
	"aphel/contracts/tasks"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/payload"
	"aphel/period"
	"aphel/query"
)

const (
	day          = 24 * time.Hour
	longestDays  = 366
	usualDays    = 30
	reportSource = "task_report_subjects_unavailable"
)

type reportQuery struct {
	From    *string `query:"from"`
	To      *string `query:"to"`
	OwnerID *string `query:"owner_id"`
}

type outcomeCount struct {
	OutcomeKey string `json:"outcome_key"`
	Calls      uint64 `json:"calls"`
}

type userReport struct {
	User      *files.User    `json:"user"`
	Calls     uint64         `json:"calls"`
	Connected uint64         `json:"connected"`
	Seconds   uint64         `json:"duration_seconds"`
	Outcomes  []outcomeCount `json:"outcomes"`
}

type report struct {
	From      string       `json:"from"`
	To        string       `json:"to"`
	Calls     uint64       `json:"calls"`
	Connected uint64       `json:"connected"`
	Seconds   uint64       `json:"duration_seconds"`
	Outcomes  []outcome    `json:"outcomes"`
	Users     []userReport `json:"users"`
}

func bound(written, name string, ends bool, zone *time.Location, problems *fault.Problems) *time.Time {
	tidy := strings.TrimSpace(written)
	if date, valid := clock.ParseDay(tidy); valid {
		midnight := date.Time
		if ends {
			midnight = midnight.AddDate(0, 0, 1)
		}
		moment, exists := period.Earliest(midnight, zone)
		if !exists {
			problems.Check(name, "is not a valid date")
			return nil
		}
		moment = moment.UTC()
		return &moment
	}
	moment, problem := payload.ParseMoment(tidy)
	if problem != "" {
		problems.Check(name, "must be an RFC 3339 instant")
		return nil
	}
	return &moment
}

func (q *reportQuery) resolve(userID string, zone *time.Location) (*tasks.ReportQuery, error) {
	var problems fault.Problems
	now := clock.Now()
	from, to := (*time.Time)(nil), &now
	if q.To != nil {
		to = bound(*q.To, "to", true, zone, &problems)
	}
	switch {
	case q.From != nil:
		from = bound(*q.From, "from", false, zone, &problems)
	case to != nil:
		start := to.Add(-usualDays * day)
		from = &start
	}
	wanted := &tasks.ReportQuery{}
	if q.OwnerID != nil && strings.TrimSpace(*q.OwnerID) != "" {
		owner := strings.TrimSpace(*q.OwnerID)
		if owner == "me" {
			owner = userID
		}
		wanted.OwnerID = &owner
	}
	if from != nil && to != nil {
		wanted.From, wanted.To = *from, *to
		switch {
		case !from.Before(*to):
			problems.Check("from", "must be before to")
		case to.Sub(*from) > longestDays*day:
			problems.Check("from", "the period can have at most "+strconv.Itoa(longestDays)+" days")
		}
	}
	return wanted, problems.Failure("invalid report period")
}

type tally struct {
	users    map[string]*userReport
	outcomes map[[2]string]*outcomeCount
	keys     map[string]bool
}

func (t *tally) add(user *files.User, made *reportedCall) {
	id := ""
	if user != nil {
		id = user.ID
	}
	entry := t.users[id]
	if entry == nil {
		entry = &userReport{User: user, Outcomes: []outcomeCount{}}
		t.users[id] = entry
	}
	entry.Calls++
	entry.Seconds += made.seconds
	if t.keys[made.outcome] {
		entry.Connected++
	}
	counted := t.outcomes[[2]string{id, made.outcome}]
	if counted == nil {
		counted = &outcomeCount{OutcomeKey: made.outcome}
		t.outcomes[[2]string{id, made.outcome}] = counted
	}
	counted.Calls++
}

func (t *tally) ranked() []userReport {
	for _, place := range slices.SortedFunc(maps.Keys(t.outcomes), func(left, right [2]string) int { return strings.Compare(left[1], right[1]) }) {
		entry := t.users[place[0]]
		entry.Outcomes = append(entry.Outcomes, *t.outcomes[place])
	}
	ranked := make([]userReport, 0, len(t.users))
	for _, id := range slices.Sorted(maps.Keys(t.users)) {
		ranked = append(ranked, *t.users[id])
	}
	slices.SortStableFunc(ranked, func(left, right userReport) int { return cmp.Compare(right.Calls, left.Calls) })
	return ranked
}

func (t *tally) count(ctx context.Context, wanted *tasks.ReportQuery) error {
	source, err := module.Require[tasks.ReportSubjects](ctx, reportSource, "task reports are not enabled")
	if err != nil {
		return err
	}
	for {
		page, err := source.Page(ctx, wanted)
		if err != nil {
			return err
		}
		users, ids := make(map[string]*files.User, len(page.Rows)), make([]string, len(page.Rows))
		for index, subject := range page.Rows {
			users[subject.ID], ids[index] = subject.User, subject.ID
		}
		made, err := reportedCalls(ctx, ids)
		if err != nil {
			return err
		}
		for index := range made {
			t.add(users[made[index].id], &made[index])
		}
		if !page.More {
			return nil
		}
		if page.After <= wanted.After {
			return fault.New(fault.Internal, "", "task report source did not advance its cursor")
		}
		wanted.After = page.After
	}
}

func reportCalls(ctx context.Context, written *reportQuery) (*report, error) {
	scope, err := access.From(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := scope.Visible(crm.ReadTasks); err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	wanted, err := written.resolve(scope.UserID, zone)
	if err != nil {
		return nil, err
	}
	known, err := findOutcomes(ctx, true)
	if err != nil {
		return nil, err
	}
	made := &tally{users: map[string]*userReport{}, outcomes: map[[2]string]*outcomeCount{}, keys: map[string]bool{}}
	for index := range known {
		made.keys[known[index].Key] = known[index].Connected
	}
	if err := made.count(ctx, wanted); err != nil {
		return nil, err
	}
	summary := &report{From: clock.Text(wanted.From), To: clock.Text(wanted.To), Outcomes: known, Users: made.ranked()}
	for index := range summary.Users {
		summary.Calls += summary.Users[index].Calls
		summary.Connected += summary.Users[index].Connected
		summary.Seconds += summary.Users[index].Seconds
	}
	return summary, nil
}
