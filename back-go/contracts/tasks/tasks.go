package tasks

import (
	"context"
	"time"

	"aphel/change"
	"aphel/contracts/timeline"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/module"
	"aphel/record"
	"aphel/worktime"
)

const (
	Record        = "tasks.task"
	ActivityType  = "tasks.activity_type"
	NoticeTaskDue = "task_due"

	CodeWriterUnavailable       = "task_writer_unavailable"
	CodeTypesUnavailable        = "task_types_unavailable"
	CodeMeetingsUnavailable     = "meeting_scheduler_unavailable"
	CodeTransactionsUnavailable = "task_transactions_unavailable"
)

var Resource = change.PublicResource{Key: Record, Schema: "ActivityResponse"}

var Contract = module.Contract{Name: "tasks", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: CreateTask.Key, Kind: module.OperationKey, Description: "Create a task: { title, activity_type_id, due_at?, owner_id?, record_type?, record_id?, description?, duration_minutes? } -> { id }"},
	{Key: ListTypes.Key, Kind: module.OperationKey, Description: "Active task types: {} -> { items: [{ id, key, name }] }"},
	{Key: CompleteTask.Key, Kind: module.OperationKey, Description: "Mark an open task as done now: { id }"},
	{Key: "tasks.remote_calendars", Kind: module.ExtensionPointKey, Description: "Owner remote calendar connection, availability and synchronization execution"},
	{Key: "tasks.reminder_source", Kind: module.ExtensionPointKey, Description: "Owned task reminder selection and delivery receipts"},
	{Key: "tasks.calendar_api", Kind: module.ExtensionPointKey, Description: "Native remote calendar provider protocol and snapshots"},
}}

type NewTask struct {
	Title           string  `json:"title"`
	TypeID          string  `json:"activity_type_id"`
	DueAt           *string `json:"due_at"`
	OwnerID         *string `json:"owner_id"`
	RecordType      *string `json:"record_type"`
	RecordID        *string `json:"record_id"`
	Description     *string `json:"description"`
	DurationMinutes *int64  `json:"duration_minutes"`
}

type Created struct {
	ID string `json:"id"`
}

type TypeName struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
}

type TypeNames struct {
	Items []TypeName `json:"items"`
}

var (
	CreateTask   = module.Operation[NewTask, Created]{Key: "tasks.create"}
	ListTypes    = module.Operation[struct{}, TypeNames]{Key: "tasks.types"}
	CompleteTask = module.Operation[Created, any]{Key: "tasks.complete"}
)

type Reminder struct {
	ID            string
	OwnerID       string
	Title         string
	DueAt         time.Time
	At            time.Time
	MinutesBefore int
}

type Reminders interface {
	Due(ctx context.Context, since, now time.Time, limit int) ([]Reminder, error)
	Sent(ctx context.Context, reminder *Reminder, now time.Time) error
}

type Link struct {
	RecordType string `json:"record_type"`
	RecordID   string `json:"record_id"`
}

type Location struct {
	Latitude   float64
	Longitude  float64
	Accuracy   *float64
	CapturedAt *string
}

type Draft struct {
	NewTask
	Status      *string
	Priority    *string
	CompletedAt *string
	Links       []Link
	Location    *Location
	Custom      record.Values
}

type Writer interface {
	Create(ctx context.Context, draft *Draft) (string, error)
}

func Create(ctx context.Context, draft *Draft) (string, error) {
	writer, found, err := module.Provider[Writer](ctx)
	if err != nil {
		return "", err
	}
	if found {
		return writer.Create(ctx, draft)
	}
	available, err := CreateTask.Available(ctx)
	if err != nil {
		return "", err
	}
	if !available {
		return "", fault.New(fault.Unavailable, CodeWriterUnavailable, "task creation is not enabled")
	}
	created, err := CreateTask.Call(ctx, draft.NewTask)
	return created.ID, err
}

type Type struct {
	ID        string
	Key       string
	Name      string
	Icon      *string
	Color     *string
	System    bool
	Active    bool
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type TypeReader interface {
	Types(ctx context.Context, withInactive bool) ([]Type, error)
}

func Types(ctx context.Context, withInactive bool) ([]Type, error) {
	reader, found, err := module.Provider[TypeReader](ctx)
	if err != nil {
		return nil, err
	}
	if found {
		return reader.Types(ctx, withInactive)
	}
	available, err := ListTypes.Available(ctx)
	if err != nil {
		return nil, err
	}
	if !available {
		return nil, fault.New(fault.Unavailable, CodeTypesUnavailable, "task types are not enabled")
	}
	named, err := ListTypes.Call(ctx, struct{}{})
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	types := make([]Type, len(named.Items))
	for index, item := range named.Items {
		types[index] = Type{ID: item.ID, Key: item.Key, Name: item.Name, Active: true, Position: index, CreatedAt: now, UpdatedAt: now}
	}
	return types, nil
}

type Meeting struct {
	TypeID      string
	Title       string
	OwnerID     string
	Record      change.Ref
	StartsAt    time.Time
	Minutes     int
	Description *string
}

type Meetings interface {
	Schedule(ctx context.Context, tx *database.Tx, meeting *Meeting) (string, error)
	Move(ctx context.Context, tx *database.Tx, id string, startsAt time.Time, minutes int) error
	Cancel(ctx context.Context, tx *database.Tx, id string) error
	Busy(ctx context.Context, ownerID string, from, to time.Time, except string) ([]worktime.Span, error)
}

func FindMeetings(ctx context.Context) (Meetings, error) {
	return module.Require[Meetings](ctx, CodeMeetingsUnavailable, "meeting scheduling is not enabled")
}

type Task struct {
	ID       string
	Record   *change.Ref
	Response *ActivityResponse
}

type Transactions interface {
	TypeForCreation(ctx context.Context, key string) (*Type, error)
	CreateCompleted(ctx context.Context, tx *database.Tx, draft *Draft) (string, error)
	Get(ctx context.Context, id string) (*Task, error)
}

func FindTransactions(ctx context.Context) (Transactions, error) {
	return module.Require[Transactions](ctx, CodeTransactionsUnavailable, "task transactions are not enabled")
}

type ReportQuery struct {
	From    time.Time
	To      time.Time
	OwnerID *string
	After   string
}

type ReportSubject struct {
	ID   string
	User *files.User
}

type ReportPage struct {
	Rows  []ReportSubject
	After string
	More  bool
}

type ReportSubjects interface {
	Page(ctx context.Context, query *ReportQuery) (*ReportPage, error)
}

type ActivityRecurrence struct {
	SeriesID  string   `json:"series_id"`
	Index     int      `json:"index"`
	Frequency string   `json:"frequency"`
	Interval  int      `json:"interval"`
	ByWeekday []string `json:"by_weekday"`
	MonthDay  *int     `json:"month_day"`
	Until     *string  `json:"until"`
	Count     *int     `json:"count"`
	Rule      string   `json:"rrule"`
	Ended     bool     `json:"ended"`
}

type ActivityLocation struct {
	Latitude   float64 `json:"latitude"`
	Longitude  float64 `json:"longitude"`
	Accuracy   *int    `json:"accuracy_m"`
	CapturedAt string  `json:"captured_at"`
	MapURL     string  `json:"map_url"`
}

type ActivityCompany struct {
	ID   string  `json:"id"`
	Name *string `json:"name"`
	Code *string `json:"code"`
}

type ActivityTypeSummary struct {
	ID    string  `json:"id"`
	Key   string  `json:"key"`
	Name  string  `json:"name"`
	Icon  *string `json:"icon"`
	Color *string `json:"color"`
}

type ActivityResponse struct {
	ID                    string                  `json:"id"`
	Title                 string                  `json:"title"`
	TypeID                string                  `json:"activity_type_id"`
	Status                string                  `json:"status"`
	Priority              string                  `json:"priority"`
	DueAt                 *string                 `json:"due_at"`
	CompletedAt           *string                 `json:"completed_at"`
	OwnerID               *string                 `json:"owner_id"`
	CreatedBy             *string                 `json:"created_by"`
	RecordType            *string                 `json:"record_type"`
	RecordID              *string                 `json:"record_id"`
	DurationMinutes       *int                    `json:"duration_minutes"`
	Description           *string                 `json:"description"`
	Location              *ActivityLocation       `json:"location"`
	LocationLatitude      *float64                `json:"location_latitude"`
	LocationLongitude     *float64                `json:"location_longitude"`
	LocationAccuracy      *int                    `json:"location_accuracy_m"`
	LocationCapturedAt    *string                 `json:"location_captured_at"`
	ReminderMinutesBefore *int                    `json:"reminder_minutes_before"`
	Recurrence            *ActivityRecurrence     `json:"recurrence"`
	CreatedAt             string                  `json:"created_at"`
	UpdatedAt             string                  `json:"updated_at"`
	Custom                record.Values           `json:"custom_fields"`
	Type                  ActivityTypeSummary     `json:"activity_type"`
	Owner                 *files.User             `json:"owner"`
	Record                *timeline.LinkedRecord  `json:"record"`
	Links                 []timeline.LinkedRecord `json:"links"`
	Company               *ActivityCompany        `json:"company"`
}
