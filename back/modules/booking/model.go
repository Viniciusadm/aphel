package booking

import (
	"slices"
	"time"

	"aphel/clock"
	"aphel/fault"
	"aphel/table"
	"aphel/worktime"
)

const (
	usualNotice   = 240
	usualHorizon  = 60
	usualInterval = 30
	usualDuration = 30

	codeTypeNotFound    = "meeting_type_not_found"
	codeSlugTaken       = "meeting_type_slug_taken"
	codeBookingNotFound = "booking_not_found"
	codeUnavailable     = "booking_slot_unavailable"
	codeNotChangeable   = "booking_not_changeable"
	codeRejected        = "booking_rejected"

	agendaRecord  = "booking.booking_availability"
	typeRecord    = "booking.meeting_type"
	bookingRecord = "booking.meeting_booking"
	meetingKey    = "meeting"
)

type locationKind string

const (
	nowhere locationKind = "none"
	video   locationKind = "video"
	address locationKind = "address"
	phone   locationKind = "phone"
)

func (locationKind) Choices() []string {
	return []string{string(nowhere), string(video), string(address), string(phone)}
}

type questionKind string

const (
	shortText questionKind = "text"
	longText  questionKind = "long_text"
)

func (questionKind) Choices() []string { return []string{string(shortText), string(longText)} }

type status string

const (
	confirmed status = "confirmed"
	canceled  status = "canceled"
)

func (status) Choices() []string { return []string{string(confirmed), string(canceled)} }

type question struct {
	Key          string       `json:"key"`
	Label        string       `json:"label"`
	Kind         questionKind `json:"kind"`
	Required     bool         `json:"required"`
	ContactField *string      `json:"contact_field"`
}

type meetingType struct {
	ID        string       `db:"id,key"`
	OwnerID   string       `db:"owner_id,fixed"`
	Slug      string       `db:"slug,audit"`
	Name      string       `db:"name,audit"`
	About     *string      `db:"description,audit"`
	Duration  uint32       `db:"duration_minutes,audit"`
	Interval  uint32       `db:"slot_interval_minutes,audit"`
	Location  locationKind `db:"location_kind,audit"`
	Place     *string      `db:"location_value,audit"`
	Questions []question   `db:"questions,audit"`
	Protected bool         `db:"spam_protection,audit"`
	RuleID    *string      `db:"distribution_rule_id,audit"`
	Active    bool         `db:"is_active,audit"`
	CreatedAt clock.Moment `db:"created_at"`
	UpdatedAt clock.Moment `db:"updated_at"`
	owner     string
	ruleLabel string
}

type booking struct {
	ID           string         `db:"id,key"`
	TypeID       string         `db:"meeting_type_id,fixed"`
	HostID       string         `db:"host_user_id,fixed"`
	RecordType   string         `db:"record_type,fixed"`
	ContactID    *string        `db:"contact_id,fixed"`
	ActivityID   *string        `db:"activity_id,fixed"`
	Status       status         `db:"status"`
	StartsAt     clock.Moment   `db:"starts_at"`
	EndsAt       clock.Moment   `db:"ends_at"`
	GuestName    string         `db:"guest_name,fixed"`
	GuestEmail   string         `db:"guest_email,fixed"`
	GuestZone    *string        `db:"guest_timezone,fixed"`
	GuestLocale  *string        `db:"guest_locale,fixed"`
	Answers      map[string]any `db:"answers,fixed"`
	Revision     int            `db:"revision"`
	CancelReason *string        `db:"cancel_reason"`
	CanceledAt   *clock.Moment  `db:"canceled_at"`
	CreatedAt    clock.Moment   `db:"created_at"`
	UpdatedAt    clock.Moment   `db:"updated_at"`
	typeName     string
	host         string
}

var (
	typeRows    = table.New[meetingType]("meeting_types")
	bookingRows = table.New[booking]("meeting_bookings")
)

func (b *booking) changeable() error {
	if b.Status != confirmed || !b.StartsAt.After(clock.Now()) {
		return notChangeable()
	}
	return nil
}

type agenda struct {
	zone       *time.Location
	weekly     []worktime.Interval
	notice     uint32
	perDay     *uint32
	before     uint32
	after      uint32
	horizon    uint32
	configured bool
	updatedAt  *time.Time
}

type agendaSnapshot struct {
	Timezone string   `json:"timezone"`
	Weekly   []string `json:"weekly_hours"`
	Notice   uint32   `json:"min_notice_minutes"`
	PerDay   *uint32  `json:"max_per_day"`
	Before   uint32   `json:"buffer_before_minutes"`
	After    uint32   `json:"buffer_after_minutes"`
	Horizon  uint32   `json:"horizon_days"`
}

func (a *agenda) snapshot() any {
	if !a.configured {
		return nil
	}
	shown := agendaSnapshot{a.zone.String(), []string{}, a.notice, a.perDay, a.before, a.after, a.horizon}
	for _, interval := range a.weekly {
		shown.Weekly = append(shown.Weekly, interval.Summary())
	}
	return shown
}

type awayPeriod struct{ from, until *time.Time }

func (p awayPeriod) covers(at time.Time) bool {
	return (p.from == nil || !p.from.After(at)) && (p.until == nil || at.Before(*p.until))
}

type host struct {
	id     string
	name   string
	email  string
	locale *string
	active bool
	agenda agenda
	weight int
	away   []awayPeriod
	teams  []string
}

func (h *host) awayAt(at time.Time) bool {
	return slices.ContainsFunc(h.away, func(period awayPeriod) bool { return period.covers(at) })
}

func typeNotFound() error {
	return fault.New(fault.NotFound, codeTypeNotFound, "meeting type was not found")
}

func bookingNotFound() error {
	return fault.New(fault.NotFound, codeBookingNotFound, "booking was not found")
}

func slugTaken() error {
	return fault.New(fault.Conflict, codeSlugTaken, "another booking link already uses this address")
}

func slotUnavailable() error {
	return fault.New(fault.Conflict, codeUnavailable, "this time is no longer available; pick another one")
}

func notChangeable() error {
	return fault.New(fault.Conflict, codeNotChangeable, "this booking was canceled or already happened")
}
