package reports

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/crud"
	"aphel/fault"
	"aphel/fields"
	"aphel/files"
	"aphel/httpapi"
	"aphel/module"
	"aphel/payload"
	"aphel/period"
	"aphel/query"
)

const (
	scheduleType    = "reports.report_schedule"
	invalidSchedule = "invalid schedule"
	mostRecipients  = 50
	mostSchedules   = 20
	searchedDays    = 400
)

type Frequency string

const (
	daily   Frequency = "daily"
	weekly  Frequency = "weekly"
	monthly Frequency = "monthly"
)

func (Frequency) Choices() []string { return []string{"daily", "weekly", "monthly"} }

type createSchedule struct {
	Frequency  Frequency `json:"frequency"`
	Weekday    *uint8    `json:"weekday"`
	DayOfMonth *uint8    `json:"day_of_month"`
	Hour       uint8     `json:"hour"`
	Minute     uint8     `json:"minute,default"`
	Preset     *string   `json:"period_preset"`
	Recipients []string  `json:"recipients"`
	Active     bool      `json:"is_active,default"`
}

func (r *createSchedule) Defaults() { r.Active = true }

type updateSchedule struct {
	Frequency  *Frequency               `json:"frequency"`
	Weekday    payload.Optional[uint8]  `json:"weekday"`
	DayOfMonth payload.Optional[uint8]  `json:"day_of_month"`
	Hour       *uint8                   `json:"hour"`
	Minute     *uint8                   `json:"minute"`
	Preset     payload.Optional[string] `json:"period_preset"`
	Recipients *[]string                `json:"recipients"`
	Active     *bool                    `json:"is_active"`
}

var scheduling = crud.Resource[schedule]{Table: schedules, Type: scheduleType, Event: "report_schedule", Save: writeRecipients, Payload: func(row *schedule) any {
	return map[string]any{"report_id": row.ReportID, "frequency": row.Frequency, "recipients": len(row.Recipients), "is_active": row.Active}
}}

type Schedule struct {
	schedule
	Recipients []files.User `json:"recipients"`
}

func (s *schedule) due(day time.Time) bool {
	switch s.Frequency {
	case weekly:
		wanted := time.Monday
		if s.Weekday != nil {
			wanted = time.Weekday(*s.Weekday % 7)
		}
		return day.Weekday() == wanted
	case monthly:
		wanted := 1
		if s.DayOfMonth != nil {
			wanted = int(*s.DayOfMonth)
		}
		return day.Day() == min(wanted, day.AddDate(0, 1, -day.Day()).Day())
	}
	return true
}

func (s *schedule) next(zone *time.Location, after time.Time) time.Time {
	today := period.LocalDay(after, zone)
	for offset := range searchedDays + 1 {
		day := today.AddDate(0, 0, offset)
		if !s.due(day) {
			continue
		}
		written := day.Add(time.Duration(s.Hour)*time.Hour + time.Duration(s.Minute)*time.Minute)
		moment, exists := period.Earliest(written, zone)
		if !exists {
			moment, exists = period.Earliest(written.Add(time.Hour), zone)
		}
		if exists && moment.After(after) {
			return moment
		}
	}
	return after.AddDate(0, 0, 1)
}

func (s *schedule) sameTiming(other *schedule) bool {
	same := func(left, right *uint8) bool { return left == right || left != nil && right != nil && *left == *right }
	return s.Frequency == other.Frequency && same(s.Weekday, other.Weekday) && same(s.DayOfMonth, other.DayOfMonth) && s.Hour == other.Hour && s.Minute == other.Minute
}

func (s *schedule) settle() {
	if s.Frequency != weekly {
		s.Weekday = nil
	}
	if s.Frequency != monthly {
		s.DayOfMonth = nil
	}
}

func recipientsOf(written []string, problems *fault.Problems) []string {
	found := []string{}
	for index, one := range written {
		id, ok := clock.ParseID(one)
		switch {
		case !ok:
			problems.Check("recipients."+strconv.Itoa(index), "must be a valid user id")
		case !slices.Contains(found, id):
			found = append(found, id)
		}
	}
	return found
}

func (s *schedule) named(ctx context.Context) (*Schedule, error) {
	people, err := members(ctx, s.Recipients, false)
	return s.naming(people), err
}

func (s *schedule) naming(people map[string]string) *Schedule {
	shown := &Schedule{*s, []files.User{}}
	for _, id := range s.Recipients {
		if name, known := people[id]; known {
			shown.Recipients = append(shown.Recipients, files.User{ID: id, Name: name})
		}
	}
	return shown
}

func listSchedules(ctx context.Context, reportID string) ([]*Schedule, error) {
	_, report, err := editable(ctx, reportID)
	if err != nil {
		return nil, err
	}
	rows, err := schedulesOf(ctx, report.ID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for index := range rows {
		ids = append(ids, rows[index].Recipients...)
	}
	people, err := members(ctx, ids, false)
	shown := make([]*Schedule, len(rows))
	for index := range rows {
		shown[index] = rows[index].naming(people)
	}
	return shown, err
}

func addSchedule(ctx context.Context, reportID string, request createSchedule) (*Schedule, error) {
	scope, report, err := editable(ctx, reportID)
	if err != nil {
		return nil, err
	}
	existing, err := countSchedules(ctx, report.ID)
	if err != nil {
		return nil, err
	}
	if existing >= mostSchedules {
		return nil, fault.Field(invalidSchedule, "report_id", fmt.Sprintf("a report has at most %d schedules", mostSchedules))
	}
	var problems fault.Problems
	row := &schedule{
		ID: clock.NewID(), ReportID: report.ID, CreatedBy: &scope.UserID, Frequency: request.Frequency, Weekday: request.Weekday, DayOfMonth: request.DayOfMonth,
		Hour: request.Hour, Minute: request.Minute, Preset: description(request.Preset), Recipients: recipientsOf(request.Recipients, &problems), Active: request.Active,
	}
	row.settle()
	if err := row.check(ctx, report, problems); err != nil {
		return nil, err
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	row.NextRunAt = clock.Moment{Time: row.next(zone, clock.Now())}
	if err := scheduling.Create(ctx, row); err != nil {
		return nil, err
	}
	return row.named(ctx)
}

func requireSchedule(ctx context.Context, reportID, written string) (*Report, *schedule, error) {
	_, report, err := editable(ctx, reportID)
	if err != nil {
		return nil, nil, err
	}
	missing := fault.New(fault.NotFound, "report_schedule_not_found", "report schedule was not found")
	id, ok := clock.ParseID(written)
	if !ok {
		return nil, nil, missing
	}
	row, err := findSchedule(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if row == nil || row.ReportID != report.ID {
		return nil, nil, missing
	}
	return report, row, nil
}

func (s *schedule) apply(request *updateSchedule) (problems fault.Problems) {
	assign(&s.Frequency, request.Frequency)
	assign(&s.Hour, request.Hour)
	assign(&s.Minute, request.Minute)
	assign(&s.Active, request.Active)
	if request.Weekday.Set {
		s.Weekday = request.Weekday.Value
	}
	if request.DayOfMonth.Set {
		s.DayOfMonth = request.DayOfMonth.Value
	}
	if request.Preset.Set {
		s.Preset = description(request.Preset.Value)
	}
	if request.Recipients != nil {
		s.Recipients = recipientsOf(*request.Recipients, &problems)
	}
	s.settle()
	return problems
}

func assign[T any](target *T, sent *T) {
	if sent != nil {
		*target = *sent
	}
}

func changeSchedule(ctx context.Context, reportID, id string, expected *time.Time, request *updateSchedule) (*Schedule, error) {
	report, current, err := requireSchedule(ctx, reportID, id)
	if err != nil {
		return nil, err
	}
	if err := scheduling.CheckVersion(expected, current); err != nil {
		return nil, err
	}
	next := *current
	if err := next.check(ctx, report, next.apply(request)); err != nil {
		return nil, err
	}
	if len(schedules.Changes(current, &next)) == 0 {
		return current.named(ctx)
	}
	if !next.sameTiming(current) || next.Active && !current.Active {
		zone, err := query.Zone(ctx)
		if err != nil {
			return nil, err
		}
		next.NextRunAt = clock.Moment{Time: next.next(zone, clock.Now())}
	}
	if err := scheduling.Update(ctx, current, &next); err != nil {
		return nil, err
	}
	return next.named(ctx)
}

func dropSchedule(ctx context.Context, reportID, id string) error {
	_, row, err := requireSchedule(ctx, reportID, id)
	if err != nil {
		return err
	}
	return scheduling.Delete(ctx, row)
}

func (s *schedule) checkTiming(problems *fault.Problems) {
	between := func(value *uint8, least, most uint8) bool { return value != nil && *value >= least && *value <= most }
	if s.Hour > 23 {
		problems.Check("hour", "must be between 0 and 23")
	}
	if s.Minute > 59 {
		problems.Check("minute", "must be between 0 and 59")
	}
	if s.Frequency == weekly && !between(s.Weekday, 1, 7) {
		problems.Check("weekday", "must be between 1 (Monday) and 7 (Sunday)")
	}
	if s.Frequency == monthly && !between(s.DayOfMonth, 1, 31) {
		problems.Check("day_of_month", "must be between 1 and 31")
	}
}

func (s *schedule) check(ctx context.Context, report *Report, problems fault.Problems) error {
	s.checkTiming(&problems)
	switch preset := (*period.Preset)(s.Preset); {
	case preset == nil:
	case report.Definition.Period == nil:
		problems.Check("period_preset", "the report has no period field")
	case !preset.Known() || *preset == period.Custom:
		problems.Check("period_preset", "must be a period preset other than custom")
	}
	if len(s.Recipients) == 0 {
		problems.Check("recipients", "must have at least one recipient")
	}
	if len(s.Recipients) > mostRecipients {
		problems.Check("recipients", fmt.Sprintf("must have at most %d recipients", mostRecipients))
	} else if err := s.checkRecipients(ctx, report, &problems); err != nil {
		return err
	}
	return fields.QueryFailure(invalidSchedule, problems)
}

func (s *schedule) checkRecipients(ctx context.Context, report *Report, problems *fault.Problems) error {
	people, err := members(ctx, s.Recipients, true)
	if err != nil {
		return err
	}
	for index, id := range s.Recipients {
		path := "recipients." + strconv.Itoa(index)
		if _, active := people[id]; !active {
			problems.Check(path, "is not an active member of the organization")
			continue
		}
		scope, err := scopeOf(ctx, id)
		if err != nil {
			return err
		}
		seen, err := report.reaches(ctx, scope)
		if err != nil {
			return err
		}
		if !seen {
			problems.Check(path, "cannot see this report")
		}
	}
	return nil
}

func scopeOf(ctx context.Context, userID string) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	return app.LoadScope(ctx, userID)
}

func (r *Report) reaches(ctx context.Context, scope *access.Scope) (bool, error) {
	registry, err := module.Registry(ctx)
	return err == nil && scope != nil && r.audience().VisibleTo(scope) && reads(registry, scope, r.RecordType), err
}

type Delivery struct {
	delivery
	Recipient *files.User `json:"recipient"`
}

func listDeliveries(ctx context.Context, reportID, id string, page httpapi.Page) ([]Delivery, int, error) {
	_, row, err := requireSchedule(ctx, reportID, id)
	if err != nil {
		return nil, 0, err
	}
	found, total, err := deliveriesOf(ctx, row.ID, page)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, len(found))
	for index := range found {
		ids[index] = found[index].UserID
	}
	people, err := members(ctx, ids, false)
	shown := make([]Delivery, len(found))
	for index := range found {
		shown[index].delivery = found[index]
		if name, known := people[ids[index]]; known {
			shown[index].Recipient = &files.User{ID: ids[index], Name: name}
		}
	}
	return shown, total, err
}

func (s *schedule) sends(userID string) bool { return slices.Contains(s.Recipients, userID) }
