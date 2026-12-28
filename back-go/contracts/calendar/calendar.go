package calendar

import (
	"context"
	"time"

	"aphel/module"
	"aphel/worktime"
)

var Contract = module.Contract{Name: "calendar", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "calendar.source", Kind: module.ExtensionPointKey, Description: "Authorized calendar entries supplied by their owner"},
	{Key: "calendar.availability", Kind: module.ExtensionPointKey, Description: "Owner-provided busy intervals for a member"},
	{Key: "calendar.working_time", Kind: module.ExtensionPointKey, Description: "Working hours and closed days of the organization, of a calendar or of a team, for business-time arithmetic"},
}}

type Category struct {
	Source string  `json:"source"`
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Icon   *string `json:"icon"`
	Color  *string `json:"color"`
}

type Owner struct {
	ID   string `json:"id"`
	Name string `json:"display_name"`
}

type Entry struct {
	ID              string   `json:"id"`
	Source          string   `json:"source"`
	RecordID        string   `json:"record_id"`
	Title           string   `json:"title"`
	DueAt           string   `json:"due_at"`
	DurationMinutes *int     `json:"duration_minutes"`
	Status          string   `json:"status"`
	Finished        bool     `json:"finished"`
	Category        Category `json:"category"`
	Owner           *Owner   `json:"owner"`
	Href            string   `json:"href"`
	UpdatedAt       string   `json:"updated_at"`
	CanUpdate       bool     `json:"can_update"`
}

type Query struct {
	From       string  `json:"from" query:"from"`
	To         string  `json:"to" query:"to"`
	OwnerID    *string `json:"owner_id" query:"owner_id"`
	TeamID     *string `json:"team_id" query:"team_id"`
	CategoryID *string `json:"category_id" query:"category_id"`
	Status     *string `json:"status" query:"status"`
	Source     *string `json:"source" query:"source"`
}

type Batch struct {
	Items     []Entry
	Total     int
	Truncated bool
}

type Source struct {
	Key        string
	Categories func(ctx context.Context) ([]Category, error)
	Entries    func(ctx context.Context, query *Query) (*Batch, error)
	Reschedule func(ctx context.Context, id, dueAt string, expected *time.Time) error
}

type Availability struct {
	Key  string
	Busy func(ctx context.Context, userID string, from, to time.Time) (busy []worktime.Span, known bool, err error)
}

type Selector struct {
	Calendar string
	Team     string
}

type BusinessCalendars interface {
	WorkingTime(ctx context.Context, selected Selector) (*worktime.WorkingTime, error)
}

func BusinessTime(ctx context.Context, selected Selector) (*worktime.WorkingTime, error) {
	calendars, found, err := module.Provider[BusinessCalendars](ctx)
	if err != nil || !found {
		return nil, err
	}
	return calendars.WorkingTime(ctx, selected)
}
