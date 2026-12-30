package booking

import (
	"context"
	"fmt"
	"strings"
	"time"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/automation"
	"aphel/contracts/calendar"
	"aphel/contracts/people"
	"aphel/contracts/site"
	"aphel/fault"
	"aphel/httpapi"
	"aphel/mailtext"
	"aphel/module"
)

const (
	mostInCalendar = 500
	usualPage      = 25
	largestPage    = 100
)

var triggers = []any{
	automation.OnRecordEvent(eventBooked, "Reunião agendada", "A contact booked a meeting through a booking link", automation.Of(people.Record)),
	automation.OnRecordEvent(eventRescheduled, "Reunião remarcada", "A meeting booked through a booking link was rescheduled", automation.Of(people.Record)),
	automation.OnRecordEvent(eventCanceled, "Reunião cancelada", "A meeting booked through a booking link was canceled", automation.Of(people.Record)),
}

var calendarSource = &calendar.Source{
	Key: key,
	Categories: func(ctx context.Context) ([]calendar.Category, error) {
		if access.Require(ctx, canManage) != nil {
			return nil, nil
		}
		return []calendar.Category{category()}, nil
	},
	Entries: calendarEntries,
	Reschedule: func(context.Context, string, string, *time.Time) error {
		return fault.New(fault.Validation, "", "bookings cannot be rescheduled from the calendar")
	},
}

func category() calendar.Category {
	return calendar.Category{Source: key, ID: key, Name: "Booking", Color: new("#0f766e")}
}

func calendarEntries(ctx context.Context, wanted *calendar.Query) (*calendar.Batch, error) {
	batch := &calendar.Batch{}
	visible, err := visibility(ctx)
	if err != nil || wanted.TeamID != nil || wanted.CategoryID != nil && *wanted.CategoryID != key || wanted.Status != nil && *wanted.Status != string(confirmed) {
		return batch, nil
	}
	from, starts := parseInstant(wanted.From)
	to, ends := parseInstant(wanted.To)
	if !starts || !ends {
		return nil, fault.New(fault.Validation, "", "invalid calendar range")
	}
	state := confirmed
	found, total, err := listBookings(ctx, visible, &bookingFilter{status: &state, from: &from, to: &to, untasked: true}, mostInCalendar, 0)
	if err != nil {
		return nil, err
	}
	batch.Total, batch.Truncated = total, total > mostInCalendar
	for index := range found {
		if known := &found[index]; wanted.OwnerID == nil || *wanted.OwnerID == known.HostID {
			batch.Items = append(batch.Items, known.entry())
		}
	}
	return batch, nil
}

func (b *booking) entry() calendar.Entry {
	return calendar.Entry{
		ID: key + ":" + b.ID, Source: key, RecordID: b.ID, Title: b.typeName + " · " + b.GuestName, DueAt: clock.Text(b.StartsAt.Time),
		DurationMinutes: new(int(b.EndsAt.Sub(b.StartsAt.Time) / time.Minute)), Status: string(b.Status), Category: category(),
		Owner: &calendar.Owner{ID: b.HostID, Name: b.host}, Href: "/booking", UpdatedAt: clock.Text(b.UpdatedAt.Time),
	}
}

var embed = &site.Embed{Kind: key, Options: activeOptions, Render: embedded}

func embedded(ctx context.Context, slug string, place site.EmbedPlace) (*site.Embedded, error) {
	found, err := findType(ctx, "slug", slug, everyone())
	if err != nil || found == nil || !found.Active {
		return nil, err
	}
	action, about := "Book a time", ""
	if strings.HasPrefix(strings.ToLower(place.Locale), "pt") {
		action = "Agendar horário"
	}
	if text := trimmed(found.About); text != nil {
		about = `<p class="site-booking-description">` + mailtext.Escape(*text) + `</p>`
	}
	return &site.Embedded{HTML: fmt.Sprintf(
		`<div class="site-booking"><p class="site-booking-name">%s</p><p class="site-booking-duration">%d min</p>%s<p><a class="site-booking-button" href="%s/book/%s">%s</a></p></div>`,
		mailtext.Escape(found.Name), found.Duration, about, mailtext.Escape(place.Mount), mailtext.Escape(found.Slug), action,
	)}, nil
}

type bookingsInput struct {
	listQuery
	Page    *uint64 `json:"page"`
	PerPage *uint64 `json:"per_page"`
}

type bookingsOutput struct {
	Data  []bookingView `json:"data"`
	Total int           `json:"total"`
}

type cancelInput struct {
	ID     string  `json:"id"`
	Reason *string `json:"reason"`
}

var listOperation = module.Handle(module.Operation[bookingsInput, *bookingsOutput]{Key: "booking.bookings"}, module.Spec{
	Effect:      module.Reads,
	Description: "Meeting bookings of the hosts within the actor's booking.manage scope: { status?: confirmed|canceled, meeting_type_id?, upcoming?, page?, per_page? } -> { data, total }",
}, func(ctx context.Context, input bookingsInput) (*bookingsOutput, error) {
	page := httpapi.Page{Number: 1, Size: usualPage}
	if input.PerPage != nil {
		page.Size = int(min(max(*input.PerPage, 1), largestPage))
	}
	if input.Page != nil {
		page.Number = int(max(*input.Page, 1))
	}
	found, total, err := bookingPage(ctx, &input.listQuery, page)
	return &bookingsOutput{found, total}, err
})

var cancelOperation = module.Handle(module.Operation[cancelInput, *bookingView]{Key: "booking.cancel"}, module.Spec{
	Effect: module.Writes, Durable: true,
	Description: "Cancel a booking as the host (the guest receives the cancellation): { id, reason? }",
}, func(ctx context.Context, input cancelInput) (*bookingView, error) {
	return cancelAsHost(ctx, input.ID, input.Reason)
})
