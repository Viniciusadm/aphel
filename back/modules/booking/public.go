package booking

import (
	"context"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/tasks"
	"aphel/database"
	"aphel/fault"
	"aphel/limit"
	"aphel/payload"

	"github.com/google/uuid"
)

const tooMany = "too many attempts; wait a little and try again"

var (
	viewLimit    = limit.Limiter{Scope: "booking.views", Limit: 120, Window: time.Minute}
	addressLimit = limit.Limiter{Scope: "booking.bookings_per_address", Limit: 10, Window: time.Hour}
	linkLimit    = limit.Limiter{Scope: "booking.bookings_per_link", Limit: 200, Window: time.Hour}
	changeLimit  = limit.Limiter{Scope: "booking.changes_per_address", Limit: 30, Window: time.Hour}
)

type publicQuestion struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Kind     questionKind `json:"kind"`
	Required bool         `json:"required"`
}

type publicType struct {
	Slug         string           `json:"slug"`
	Name         string           `json:"name"`
	About        *string          `json:"description"`
	Duration     uint32           `json:"duration_minutes"`
	Location     locationKind     `json:"location_kind"`
	Host         *string          `json:"host_name"`
	Organization string           `json:"organization_name"`
	Timezone     string           `json:"timezone"`
	Questions    []publicQuestion `json:"questions"`
	Protected    bool             `json:"spam_protection"`
}

type publicBooking struct {
	Status       status       `json:"status"`
	StartsAt     clock.Moment `json:"starts_at"`
	EndsAt       clock.Moment `json:"ends_at"`
	Slug         string       `json:"slug"`
	TypeName     string       `json:"meeting_type_name"`
	Duration     uint32       `json:"duration_minutes"`
	Host         string       `json:"host_name"`
	Organization string       `json:"organization_name"`
	Location     locationKind `json:"location_kind"`
	Place        *string      `json:"location_value"`
	GuestName    string       `json:"guest_name"`
	GuestEmail   string       `json:"guest_email"`
	Timezone     string       `json:"timezone"`
	CancelReason *string      `json:"cancel_reason"`
	Changeable   bool         `json:"can_change"`
	Token        string       `json:"manage_token"`
}

type freeSlots struct {
	Slots []slot `json:"slots"`
}

type windowQuery struct {
	From string `query:"from"`
	To   string `query:"to"`
}

type moveRequest struct {
	_        payload.Strict
	StartsAt string `json:"starts_at"`
}

type cancelRequest struct {
	_      payload.Strict
	Reason *string `json:"reason"`
}

func (b *booking) public(ctx context.Context, t *meetingType, zone *time.Location, signs signer) (*publicBooking, error) {
	name, _, err := organizationZone(ctx)
	return &publicBooking{
		Status: b.Status, StartsAt: b.StartsAt, EndsAt: b.EndsAt, Slug: t.Slug, TypeName: t.Name, Duration: t.Duration, Host: b.host, Organization: name,
		Location: t.Location, Place: t.Place, GuestName: b.GuestName, GuestEmail: b.GuestEmail, Timezone: zone.String(), CancelReason: b.CancelReason,
		Changeable: b.changeable() == nil, Token: signs.token(b.ID),
	}, err
}

func publicTypeOf(ctx context.Context, slug string) (*publicType, error) {
	t, err := resolve(ctx, slug)
	if err != nil {
		return nil, err
	}
	name, zone, err := organizationZone(ctx)
	if err != nil {
		return nil, err
	}
	shown := &publicType{
		Slug: t.Slug, Name: t.Name, About: t.About, Duration: t.Duration, Location: t.Location, Organization: name, Protected: t.Protected,
		Questions: make([]publicQuestion, len(t.Questions)),
	}
	for index, asked := range t.Questions {
		shown.Questions[index] = publicQuestion{asked.Key, asked.Label, asked.Kind, asked.Required}
	}
	if t.RuleID == nil {
		owner, err := findHost(ctx, t.OwnerID)
		if err != nil {
			return nil, err
		}
		shown.Host, zone = &t.owner, owner.agenda.zone
	}
	shown.Timezone = zone.String()
	return shown, nil
}

func slotsOf(ctx context.Context, slug string, wanted window) (*freeSlots, error) {
	if err := wanted.check(); err != nil {
		return nil, err
	}
	t, err := resolve(ctx, slug)
	if err != nil {
		return nil, err
	}
	hosts, err := t.hosts(ctx)
	if err != nil {
		return nil, err
	}
	found, err := t.free(ctx, hosts, wanted, nil)
	shown := &freeSlots{Slots: []slot{}}
	for _, free := range found {
		shown.Slots = append(shown.Slots, free...)
	}
	shown.Slots = merged(shown.Slots)
	return shown, err
}

func signed(ctx context.Context, token string) (*booking, signer, error) {
	id, signature := splitToken(token)
	if id == nil {
		return nil, nil, bookingNotFound()
	}
	signs, err := readSigner(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !signs.verified(id, signature) {
		return nil, nil, bookingNotFound()
	}
	found, err := findBooking(ctx, uuid.UUID(id).String(), everyone())
	return found, signs, err
}

func (b *booking) shown(ctx context.Context, signs signer) (*publicBooking, error) {
	t, err := findType(ctx, "id", b.TypeID, everyone())
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, bookingNotFound()
	}
	known, err := findHost(ctx, b.HostID)
	if err != nil {
		return nil, err
	}
	return b.public(ctx, t, known.agenda.zone, signs)
}

func manage(ctx context.Context, token string) (*publicBooking, error) {
	found, signs, err := signed(ctx, token)
	if err != nil {
		return nil, err
	}
	return found.shown(ctx, signs)
}

func (b *booking) hosted(ctx context.Context) (*meetingType, []*host, error) {
	t, err := findType(ctx, "id", b.TypeID, everyone())
	if err != nil {
		return nil, nil, err
	}
	if t == nil || !t.Active {
		return nil, nil, notChangeable()
	}
	hosts, err := hosting(ctx, []string{b.HostID})
	if err == nil && len(hosts) == 0 {
		err = notChangeable()
	}
	return t, hosts, err
}

func slotsToMove(ctx context.Context, token string, wanted window) (*freeSlots, error) {
	if err := wanted.check(); err != nil {
		return nil, err
	}
	known, _, err := signed(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := known.changeable(); err != nil {
		return nil, err
	}
	t, hosts, err := known.hosted(ctx)
	if err != nil {
		return nil, err
	}
	free, err := t.free(ctx, hosts, wanted, known)
	if err != nil {
		return nil, err
	}
	return &freeSlots{append([]slot{}, free[0]...)}, nil
}

func move(ctx context.Context, token, written string) (*publicBooking, error) {
	known, signs, err := signed(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := known.changeable(); err != nil {
		return nil, err
	}
	at, valid := parseInstant(written)
	if !valid {
		return nil, fault.Field(invalidBooking, "starts_at", notAnInstant)
	}
	t, hosts, err := known.hosted(ctx)
	if err != nil {
		return nil, err
	}
	available, err := t.freeAt(ctx, hosts, at, known)
	if err != nil {
		return nil, err
	}
	if len(available) == 0 {
		return nil, slotUnavailable()
	}
	if err := available[0].keepAgenda(ctx); err != nil {
		return nil, err
	}
	before := *known
	known.StartsAt, known.EndsAt = clock.Moment{Time: at}, clock.Moment{Time: at.Add(minutes(t.Duration))}
	known.UpdatedAt = clock.Moment{Time: clock.Now()}
	known.Revision++
	if err := transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := t.reserve(ctx, tx, available[0], at, known.ID); err != nil {
			return err
		}
		if err := known.save(ctx, tx); err != nil {
			return err
		}
		if err := known.announce(ctx, tx, eventRescheduled, []change.Field{
			{Field: "starts_at", Old: before.StartsAt, New: known.StartsAt}, {Field: "ends_at", Old: before.EndsAt, New: known.EndsAt},
		}); err != nil {
			return err
		}
		return known.follow(ctx, tx, func(ctx context.Context, meetings tasks.Meetings) error {
			return meetings.Move(ctx, tx, *known.ActivityID, at, int(t.Duration))
		})
	}); err != nil {
		return nil, err
	}
	return known.public(ctx, t, available[0].agenda.zone, signs)
}

func cancelAsGuest(ctx context.Context, token string, reason *string) (*publicBooking, error) {
	known, signs, err := signed(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := known.cancel(ctx, reason); err != nil {
		return nil, err
	}
	return known.shown(ctx, signs)
}
