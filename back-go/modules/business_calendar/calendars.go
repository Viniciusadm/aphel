package business_calendar

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/calendar"
	"aphel/crud"
	"aphel/database"
	"aphel/fault"
	"aphel/query"
	"aphel/tenant"
	"aphel/worktime"
)

const (
	reference = "business_calendar.calendar"

	codeNotFound        = "business_calendar_not_found"
	codeNameTaken       = "business_calendar_name_taken"
	codeDefaultRequired = "business_calendar_default_required"
	codeTooMany         = "too_many_business_calendars"

	eventCreated = "business_calendar.created"
	eventUpdated = "business_calendar.updated"
	eventDeleted = "business_calendar.deleted"
)

type happened struct {
	Name      string `json:"name"`
	IsDefault bool   `json:"is_default"`
}

func tooMany() string {
	return fmt.Sprintf("an organization can have at most %d business calendars", mostCalendars)
}

func list(ctx context.Context) ([]businessCalendar, error) {
	found, err := findCalendars(ctx, everyCalendar)
	return append([]businessCalendar{}, found...), err
}

func get(ctx context.Context, written string) (*businessCalendar, error) {
	missing := fault.New(fault.NotFound, codeNotFound, "the business calendar was not found")
	id, valid := clock.ParseID(strings.TrimSpace(written))
	if !valid {
		return nil, missing
	}
	found, err := findCalendar(ctx, id)
	if err == nil && found == nil {
		err = missing
	}
	return found, err
}

func create(ctx context.Context, request *saveRequest) (*businessCalendar, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	known, err := countCalendars(ctx)
	if err != nil {
		return nil, err
	}
	if known >= mostCalendars {
		return nil, fault.New(fault.Validation, codeTooMany, tooMany())
	}
	if request.Name == nil {
		return nil, fault.Field(refusedCalendar, "name", "must not be empty")
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	now := clock.Instant{Time: clock.Now()}
	blank := businessCalendar{ID: clock.NewID(), CreatedAt: now, UpdatedAt: now, settings: settings{
		Timezone: zone.String(), WeeklyHours: worktime.Entries(worktime.BusinessWeek()), Closures: []closure{}, TeamIDs: []string{},
	}}
	created, err := prepare(ctx, request, blank)
	if err != nil {
		return nil, err
	}
	created.IsDefault = created.IsDefault || known == 0
	changes, err := change.Between(nil, created.settings)
	if err != nil {
		return nil, err
	}
	return created, commit(ctx, created, eventCreated, changes, saveCalendar)
}

func prepare(ctx context.Context, request *saveRequest, current businessCalendar) (*businessCalendar, error) {
	next, err := request.onto(ctx, current)
	if err != nil {
		return nil, err
	}
	taken, err := nameTaken(ctx, next.Name, next.ID)
	if err == nil && taken {
		err = fault.New(fault.Conflict, codeNameTaken, "another business calendar already has this name")
	}
	return next, err
}

func commit(ctx context.Context, subject *businessCalendar, event string, changes []change.Field, write func(context.Context, *database.Tx, *businessCalendar) error) error {
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := write(ctx, tx, subject); err != nil {
			return err
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: reference, ID: subject.ID}, Type: event, Payload: happened{subject.Name, subject.IsDefault}, Changes: changes,
		})
	})
}

func update(ctx context.Context, id string, request *saveRequest, expected *time.Time) (*businessCalendar, error) {
	if err := access.Require(ctx, canManage); err != nil {
		return nil, err
	}
	current, err := get(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := crud.CheckVersion(expected, current.UpdatedAt.Time); err != nil {
		return nil, err
	}
	if current.IsDefault && request.IsDefault != nil && !*request.IsDefault {
		return nil, fault.New(fault.Validation, codeDefaultRequired, "choose another calendar as the default instead")
	}
	next, err := prepare(ctx, request, *current)
	if err != nil {
		return nil, err
	}
	changes, err := change.Between(current.settings, next.settings)
	if err != nil || len(changes) == 0 {
		return current, err
	}
	next.UpdatedAt.Time = clock.Now()
	return next, commit(ctx, next, eventUpdated, changes, saveCalendar)
}

func remove(ctx context.Context, id string) error {
	if err := access.Require(ctx, canManage); err != nil {
		return err
	}
	current, err := get(ctx, id)
	if err != nil {
		return err
	}
	if current.IsDefault {
		return fault.New(fault.Validation, codeDefaultRequired, "the default calendar cannot be deleted; choose another default first")
	}
	changes, err := change.Between(current.settings, nil)
	if err != nil {
		return err
	}
	return commit(ctx, current, eventDeleted, changes, deleteCalendar)
}

type calendars struct{}

func (calendars) WorkingTime(ctx context.Context, selected calendar.Selector) (*worktime.WorkingTime, error) {
	chosen, err := selectCalendar(ctx, selected)
	if err != nil {
		return nil, err
	}
	if chosen != nil {
		return chosen.workingTime()
	}
	zone, err := query.Zone(ctx)
	if err != nil {
		return nil, err
	}
	return worktime.New(zone, worktime.BusinessWeek()), nil
}
