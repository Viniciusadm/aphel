package booking

import (
	"context"

	"aphel/clock"
	"aphel/fault"
	"aphel/httpapi"
)

type listQuery struct {
	Status   *status `query:"status" json:"status"`
	TypeID   *string `query:"meeting_type_id" json:"meeting_type_id"`
	Upcoming *bool   `query:"upcoming" json:"upcoming"`
}

type bookingView struct {
	ID           string         `json:"id"`
	Type         reference      `json:"meeting_type"`
	Host         reference      `json:"host"`
	ContactID    *string        `json:"contact_id"`
	ActivityID   *string        `json:"activity_id"`
	Status       status         `json:"status"`
	StartsAt     clock.Moment   `json:"starts_at"`
	EndsAt       clock.Moment   `json:"ends_at"`
	GuestName    string         `json:"guest_name"`
	GuestEmail   string         `json:"guest_email"`
	GuestZone    *string        `json:"guest_timezone"`
	Answers      map[string]any `json:"answers"`
	CancelReason *string        `json:"cancel_reason"`
	CanceledAt   *clock.Moment  `json:"canceled_at"`
	CreatedAt    clock.Moment   `json:"created_at"`
}

func (b *booking) view() bookingView {
	return bookingView{
		b.ID, reference{b.TypeID, b.typeName}, reference{b.HostID, b.host}, b.ContactID, b.ActivityID, b.Status, b.StartsAt, b.EndsAt,
		b.GuestName, b.GuestEmail, b.GuestZone, b.Answers, b.CancelReason, b.CanceledAt, b.CreatedAt,
	}
}

func bookingPage(ctx context.Context, wanted *listQuery, page httpapi.Page) ([]bookingView, int, error) {
	visible, err := visibility(ctx)
	if err != nil {
		return nil, 0, err
	}
	filter := &bookingFilter{status: wanted.Status}
	if id := trimmed(wanted.TypeID); id != nil {
		known, valid := clock.ParseID(*id)
		if !valid {
			return nil, 0, fault.Field("invalid filter", "meeting_type_id", "must be a UUID")
		}
		filter.typeID = known
	}
	if wanted.Upcoming != nil && *wanted.Upcoming {
		filter.after = new(clock.Now())
	}
	found, total, err := listBookings(ctx, visible, filter, page.Size, page.Offset())
	shown := make([]bookingView, len(found))
	for index := range found {
		shown[index] = found[index].view()
	}
	return shown, total, err
}

func cancelAsHost(ctx context.Context, written string, reason *string) (*bookingView, error) {
	visible, err := visibility(ctx)
	if err != nil {
		return nil, err
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return nil, bookingNotFound()
	}
	found, err := findBooking(ctx, id, visible)
	if err != nil {
		return nil, err
	}
	if err := found.cancel(ctx, reason); err != nil {
		return nil, err
	}
	shown := found.view()
	return &shown, nil
}
