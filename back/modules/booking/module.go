package booking

import (
	"aphel/access"
	"aphel/change"
	"aphel/contracts/assignment"
	contract "aphel/contracts/booking"
	"aphel/contracts/crm"
	"aphel/contracts/people"
	cleanup "aphel/contracts/reference_cleanup"
	"aphel/jobs"
	"aphel/module"
)

const (
	key       = "booking"
	canManage = access.Permission(crm.ManageBooking)

	eventAvailability = "booking_availability.updated"
	eventTypeCreated  = "meeting_type.created"
	eventTypeUpdated  = "meeting_type.updated"
	eventTypeDeleted  = "meeting_type.deleted"
	eventBooked       = contract.EventBooked
	eventRescheduled  = "meeting.rescheduled"
	eventCanceled     = "meeting.canceled"
)

var Module = module.Module{
	Key:         key,
	Name:        "Booking",
	Description: "Booking links: availability, meeting types, team links and the public booking page",
	Requires:    []string{"tasks", people.Key},
	After:       []string{assignment.Key},
	Contracts:   []module.Contract{contract.Contract},
	Permissions: []access.Definition{{Permission: canManage, RecordScoped: true, Roles: []string{"admin", "manager", "member"}}},
	Tables:      []string{"booking_availability", "meeting_bookings", "meeting_types"},
	Routes:      routes,
	Jobs:        map[string]jobs.Handler{emailJob: sendLetter},
	Public: []change.PublicEvent{
		{Type: eventBooked, Resource: people.Resource, Description: "The contact booked a meeting through a booking link"},
		{Type: eventRescheduled, Resource: people.Resource, Description: "A meeting booked by the contact through a booking link was rescheduled"},
		{Type: eventCanceled, Resource: people.Resource, Description: "A meeting booked by the contact through a booking link was canceled"},
	},
	Extensions: append([]any{
		module.PublicPath("book"), embed, calendarSource, listOperation, cancelOperation,
		&cleanup.Reference{Kinds: []string{assignment.Rule}, Removed: forgetRule},
	}, triggers...),
	Migrations: []module.Migration{{Version: 1, Description: "create booking", File: "0001_create_booking.sql"}},
}
